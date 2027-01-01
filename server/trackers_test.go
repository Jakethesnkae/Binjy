package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTrackers(t *testing.T) {
	var mu sync.Mutex
	var heard []string
	allowed, renewed, tired := false, 0, false
	say := func(w http.ResponseWriter, status int, body string) { w.WriteHeader(status); io.WriteString(w, body) }
	service := func(kind string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			body := strings.TrimSpace(string(raw))
			sent, _ := url.ParseQuery(body)
			mu.Lock()
			defer mu.Unlock()
			switch r.URL.Path {
			case "/oauth/device/code", "/oauth2/device", "/oauth/device-authorization/":
				if kind != "trakt" && sent.Get("client_id") != kind+"-id" || kind == "trakt" && !strings.Contains(body, "trakt-id") {
					say(w, 400, "{}")
					return
				}
				say(w, 200, `{"device_code":"hidden","user_code":"ABCD","verification_uri":"https://`+kind+`.example/pin"}`)
				return
			case "/oauth/device/token", "/oauth2/token", "/oauth/token/", "/oauth/token":
				if kind == "trakt" && (!strings.Contains(body, `"client_id":"trakt-id"`) || strings.Contains(body, "secret")) {
					t.Error("not what Trakt wants:", body)
				}
				switch {
				case strings.Contains(body, "refresh_token"):
					renewed++
					say(w, 200, `{"access_token":"new","refresh_token":"r2","expires_in":604800}`)
				case !allowed:
					say(w, 400, `{"error":"authorization_pending"}`)
				default:
					say(w, 200, `{"access_token":"old","refresh_token":"r1","expires_in":604800}`)
				}
				return
			}
			key := r.Header.Get("Authorization")
			if kind == "mdblist" && r.URL.Query().Get("apikey") == "a-good-key" {
				key = "Bearer old"
			}
			if key != "Bearer old" && key != "Bearer new" || tired && key == "Bearer old" {
				say(w, 401, "{}")
				return
			}
			if kind == "trakt" && r.Header.Get("trakt-api-key") != "trakt-id" || kind == "simkl" && r.URL.Query().Get("client_id") != "simkl-id" {
				t.Error(kind, "doesn't know who is asking")
			}
			if strings.HasPrefix(r.URL.Path, "/user") {
				say(w, 200, map[string]string{"trakt": `{"user":{"username":"jay"}}`, "simkl": `{"user":{"name":"jay"}}`, "mdblist": `{"username":"jay"}`}[kind])
				return
			}
			heard = append(heard, kind+" "+r.URL.Path+" "+body)
			say(w, 200, "{}")
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	was, door := []string{traktAPI, simklAPI, mdbAPI, traktDoor}, doorAt
	waits := trackerWaits
	traktAPI, simklAPI, mdbAPI, trackerWaits = service("trakt"), service("simkl"), service("mdblist"), []time.Duration{0}
	traktDoor = traktAPI
	t.Cleanup(func() {
		traktAPI, simklAPI, mdbAPI, traktDoor, doorAt, trackerWaits = was[0], was[1], was[2], was[3], door, waits
	})

	// app.mizly.org, which has the ids
	accounts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/services" || r.Header.Get("X-Internal-Key") != "k" {
			say(w, 404, "{}")
			return
		}
		say(w, 200, `{"data":{"trakt":{"id":"trakt-id"},"simkl":{"id":"simkl-id"},"mdblist":{"id":"mdblist-id"}}}`)
	}))
	defer accounts.Close()
	at, _ := url.Parse(accounts.URL)
	home := httptest.NewServer((&App{hub: newHub(), auth: at, key: "k"}).routes())
	defer home.Close()
	doorAt = home.URL
	if res, err := http.Get(home.URL + "/api/services"); err != nil {
		t.Fatal(err)
	} else if raw, _ := io.ReadAll(res.Body); !strings.Contains(string(raw), `"trakt":"trakt-id"`) {
		t.Fatal(string(raw))
	}

	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		say(w, 200, cmp.Or(map[string]string{
			"m1": `{"Items":[{"Id":"m1","Type":"Movie","Name":"Film","ProviderIds":{"Imdb":"tt0133093","Tmdb":"603"}}]}`,
			"e1": `{"Items":[{"Id":"e1","Type":"Episode","Name":"One","SeriesName":"Nice","SeriesId":"s1","ParentIndexNumber":2,"IndexNumber":1}]}`,
			"s1": `{"Items":[{"Id":"s1","Type":"Series","Name":"Nice","ProviderIds":{"Tvdb":"900"}}]}`,
		}[r.URL.Query().Get("Ids")], `{"Items":[]}`))
	}))
	defer jelly.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"})
	den := a.local.has.Connections[0].ID

	for _, kind := range []string{"trakt", "simkl", "mdblist"} {
		mu.Lock()
		allowed = false
		mu.Unlock()
		var d struct{ Key, Code, Link string }
		raw := call(200, "/api/trackers/"+kind+"/code", object{})
		json.Unmarshal([]byte(raw), &d)
		if d.Code != "ABCD" || !strings.HasPrefix(d.Link, "https://"+kind+".example/pin") || strings.Contains(raw, "hidden") {
			t.Fatal(kind, raw)
		}
		if got := call(200, "/api/trackers/code/"+d.Key, nil); !strings.Contains(got, `"approved":false`) {
			t.Error(kind, got)
		}
		mu.Lock()
		allowed = true
		mu.Unlock()
		call(200, "/api/trackers/code/"+d.Key, nil)
		call(400, "/api/trackers/code/"+d.Key, nil) // it works once
	}
	if got := call(200, "/api/trackers", nil); strings.Count(got, `"account":"jay"`) != 3 || strings.Contains(got, "old") {
		t.Error(got)
	}

	hears := func(what string, want ...string) {
		t.Helper()
		var got []string
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && len(got) < len(want); time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			got = slices.Clone(heard)
			mu.Unlock()
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", what, got, want)
		}
		mu.Lock()
		heard = nil
		mu.Unlock()
	}
	mark := func(what string, stars float64, id string) {
		call(200, "/api/mark", object{"what": what, "stars": stars, "items": []object{{"server": den, "id": id}}})
	}
	mark("watched", 0, "m1")
	film := `{"movies":[{"ids":{"imdb":"tt0133093","tmdb":603}}]}`
	hears("a film", "mdblist /sync/watched "+film, `simkl /sync/history {"movies":[{"ids":{"imdb":"tt0133093","tmdb":"603"}}]}`, "trakt /sync/history "+film)
	mu.Lock()
	tired = true // the sign-ins ran out
	mu.Unlock()
	mark("watched", 0, "e1")
	show := `{"shows":[{"ids":{"tvdb":900},"seasons":[{"episodes":[{"number":1}],"number":2}]}]}`
	hears("an episode", "mdblist /sync/watched "+show, `simkl /sync/history {"shows":[{"ids":{"tvdb":"900"},"seasons":[{"episodes":[{"number":1}],"number":2}]}]}`, "trakt /sync/history "+show)
	if renewed != 3 {
		t.Error("renewed", renewed, "times")
	}
	mark("save", 0, "m1")
	hears("for later", `mdblist /watchlist/items/add {"movies":[{"imdb":"tt0133093","tmdb":603}]}`, `simkl /sync/add-to-list {"movies":[{"ids":{"imdb":"tt0133093","tmdb":"603"},"to":"plantowatch"}]}`, "trakt /sync/watchlist "+film)
	a.trackersOf(a.local.has.ID).tell("rate", 4.5, watchedOn{adapterFor(*a.keptBy(a.local.has.ID, func(c *kept) bool { return c.Type == "jellyfin" })), "m1"})
	stars := `{"movies":[{"ids":{"imdb":"tt0133093","tmdb":603},"rating":9}]}`
	hears("stars", "mdblist /sync/ratings "+stars, `simkl /sync/ratings {"movies":[{"ids":{"imdb":"tt0133093","tmdb":"603"},"rating":9}]}`, "trakt /sync/ratings "+stars)
	if renewed != 3 {
		t.Error("renewed again:", renewed)
	}

	mu.Lock()
	tired = false
	mu.Unlock()
	call(400, "/api/trackers/mdblist/key", object{"key": "not a key"})
	call(400, "/api/trackers/mdblist/key", object{"key": "another-key"})
	call(200, "/api/trackers/mdblist/key", object{"key": " a-good-key "})

	call(200, "/api/profiles/kids", object{"age": 10, "pin": "1234"})
	call(400, "/api/trackers", nil) // not for a child
}

// What happened while a service was away gets there later, in the order that it happened, and nobody else waits for it.
func TestTrackerAway(t *testing.T) {
	var mu sync.Mutex
	var heard []string
	var line telling
	back, other := make(chan struct{}), make(chan struct{})
	for n := range 3 {
		line.add("jay trakt", func() {
			<-back
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, fmt.Sprint(n))
		})
	}
	line.add("ann trakt", func() { close(other) })
	select {
	case <-other:
	case <-time.After(3 * time.Second):
		t.Fatal("one person waits for another")
	}
	close(back)
	done := make(chan struct{})
	line.add("jay trakt", func() { close(done) })
	<-done
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(heard, []string{"0", "1", "2"}) {
		t.Error(heard)
	}
}

// Renewing one person's sign-in holds up nobody else's.
func TestTrackerTurns(t *testing.T) {
	started, slow := make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-slow
		w.WriteHeader(500)
	}))
	defer s.Close()
	was := simklAPI
	simklAPI = s.URL
	defer func() { simklAPI = was }()
	a, _, _ := inApp(t)
	key := func(until time.Duration) string {
		return (&trackerKey{Access: "a", Again: "r", Until: time.Now().Add(until)}).seal()
	}
	over := make(chan struct{})
	go func() {
		a.keyOf(t.Context(), &Connection{Type: "simkl", user: "jay", Token: key(0)}, false)
		close(over)
	}()
	<-started
	quick := make(chan struct{})
	go func() {
		a.keyOf(t.Context(), &Connection{Type: "simkl", user: "ann", Token: key(1000 * time.Hour)}, false)
		close(quick)
	}()
	select {
	case <-quick:
	case <-time.After(3 * time.Second):
		t.Error("she waits for his")
	}
	close(slow)
	<-over
}
