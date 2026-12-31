package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMetaDB(t *testing.T) {
	var mu sync.Mutex
	var heard []string
	allowed, busy := false, 1
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := strings.TrimSpace(string(raw))
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/connect":
			json.NewEncoder(w).Encode(object{"user_code": "ABCD", "verification_uri": "https://metadb.net/connect", "device_code": "hidden"})
			return
		case "/api/connect/token":
			if !allowed {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"api_key":"mdb_1","username":"jay"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer mdb_1" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/api/v1/me" {
			io.WriteString(w, `{"username":"jay"}`)
			return
		}
		if busy > 0 {
			busy--
			w.WriteHeader(503)
			return
		}
		if strings.Contains(body, `"episode":9`) { // MetaDB doesn't know this one
			w.WriteHeader(400)
			return
		}
		heard = append(heard, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1/")+" "+body)
		w.WriteHeader(204)
	}))
	defer meta.Close()
	was, waits := metaDB, metaWaits
	metaDB, metaWaits = meta.URL, []time.Duration{0, 0}
	defer func() { metaDB, metaWaits = was, waits }()

	episode := func(id string, n string) string {
		return `{"Id":"` + id + `","Type":"Episode","Name":"One","SeriesName":"Nice","SeriesId":"s1","ParentIndexNumber":2,"IndexNumber":` + n + `,"ProviderIds":{"Tvdb":"5555"}}`
	}
	titles := map[string]string{
		"m1": `{"Id":"m1","Type":"Movie","Name":"Film","ProviderIds":{"Imdb":"tt0133093","Tmdb":"603"},"MediaSources":[{"Id":"m1"}]}`,
		"m2": `{"Id":"m2","Type":"Movie","Name":"Home video","MediaSources":[{"Id":"m2"}]}`,
		"s1": `{"Id":"s1","Type":"Series","Name":"Nice","ProviderIds":{"Tvdb":"900"}}`,
		"e1": episode("e1", "1"), "e2": episode("e2", "2"), "e9": episode("e9", "9"),
	}
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Episodes"):
			io.WriteString(w, `{"Items":[`+titles["e1"]+","+titles["e2"]+`,{"Id":"e0","Type":"Episode","ParentIndexNumber":0,"IndexNumber":1}]}`)
		case strings.HasSuffix(r.URL.Path, "/PlaybackInfo"):
			io.WriteString(w, `{"PlaySessionId":"p","MediaSources":[{"Id":"m1","SupportsDirectPlay":true}]}`)
		case r.URL.Path == "/Items":
			io.WriteString(w, `{"Items":[`+titles[r.URL.Query().Get("Ids")]+`]}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer jelly.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"})
	den := a.local.has.Connections[0].ID
	hears := func(what string, want ...string) {
		t.Helper()
		var got []string
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			got = slices.Clone(heard)
			mu.Unlock()
			if len(got) >= max(1, len(want)) {
				break
			}
			if len(want) == 0 && time.Until(end) < 2800*time.Millisecond {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", what, got, want)
		}
		mu.Lock()
		heard = nil
		mu.Unlock()
	}

	// Connecting, with a code or a key
	var d struct{ Key, Code, URL string }
	raw := call(200, "/api/metadb/code", object{})
	json.Unmarshal([]byte(raw), &d)
	if d.Code != "ABCD" || d.URL != "https://metadb.net/connect" || strings.Contains(raw, "hidden") {
		t.Fatal(raw)
	}
	call(400, "/api/connect/quick/"+d.Key, nil) // that's for Jellyfin
	if got := call(200, "/api/metadb/code/"+d.Key, nil); !strings.Contains(got, `"approved":false`) {
		t.Error(got)
	}
	mu.Lock()
	allowed = true
	mu.Unlock()
	call(200, "/api/metadb/code/"+d.Key, nil)
	call(400, "/api/metadb/code/"+d.Key, nil) // it works once
	call(400, "/api/metadb", object{"key": "mdb_wrong"})
	call(200, "/api/metadb", object{"key": " mdb_1 "})
	if got := call(200, "/api/metadb", nil); !strings.Contains(got, `"name":"jay"`) || strings.Contains(got, "mdb_1") {
		t.Error(got)
	}

	mark := func(what string, stars float64, ids ...string) {
		items := []object{}
		for _, id := range ids {
			items = append(items, object{"server": den, "id": id})
		}
		call(200, "/api/mark", object{"what": what, "stars": stars, "items": items})
	}
	mark("watched", 0, "m1") // busy at first
	hears("a film", "PUT me/watched/movie/603 ")
	mark("unwatched", 0, "m1")
	hears("not seen after all", "DELETE me/watched/movie/603 ")
	mark("save", 0, "s1")
	hears("for later", "PUT me/watchlist/tv/tvdb-900 ")
	mark("watched", 0, "e1", "e9", "e2")
	hears("a season with one that it doesn't know", `PUT me/watched/tv/tvdb-900 {"episodes":[{"episode":1,"season":2}]}`, `PUT me/watched/tv/tvdb-900 {"episodes":[{"episode":2,"season":2}]}`)
	mark("watched", 0, "s1")
	hears("a whole show, without specials", `PUT me/watched/tv/tvdb-900 {"episodes":[{"episode":1,"season":2},{"episode":2,"season":2}]}`)
	mark("watched", 0, "m2")
	hears("a title that nobody knows")
	theirs := func(kind string) *Connection {
		return a.keptBy(a.local.has.ID, func(c *kept) bool { return c.Type == kind })
	}
	if err := theirs("metadb").tellMetaDB(t.Context(), "rate", 4.5, watchedOn{adapterFor(*theirs("jellyfin")), "m1"}); err != nil {
		t.Error(err)
	}
	hears("stars", `PUT movie/603/rating {"score":9}`)

	// Watching
	play := func(extra bool) string {
		var p struct{ Play string }
		json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "m1", "extra": extra, "can": []string{"everything"}})), &p)
		return p.Play
	}
	key := play(false)
	call(200, "/api/ping/"+key, object{"at": 50, "length": 100})
	hears("halfway")
	call(200, "/api/ping/"+key, object{"at": 95, "length": 100, "told": true})
	call(200, "/api/ping/"+key, object{"at": 97, "length": 100})
	call(200, "/api/stop/"+key, object{"at": 99, "length": 100})
	hears("once at the end", "PUT me/watched/movie/603 ")
	key = play(true)
	call(200, "/api/stop/"+key, object{"at": 99, "length": 100})
	hears("a trailer")

	call(200, "/api/profiles/kids", object{"age": 10, "pin": "1234"})
	call(400, "/api/metadb", nil) // not for a child
}
