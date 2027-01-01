package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A Seerr that answers like the real one, with its protection against other sites turned on.
func fakeSeerr(t *testing.T, kind string, asked *[]string) *httptest.Server {
	const film = `{"id":603,"mediaType":"movie","title":"The Matrix","releaseDate":"1999-03-31","posterPath":"/a-b.jpg","overview":"Neo"`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		say := func(status int, text string) { w.WriteHeader(status); io.WriteString(w, text) }
		http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: "a%2Bb", Path: "/"})
		if r.Method == "POST" && r.Header.Get("X-Xsrf-Token") != "a+b" {
			say(403, `{"message":"invalid csrf token"}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		id, _ := r.Cookie("connect.sid")
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		switch {
		case path == "settings/public":
			say(200, `{"applicationTitle":"Requests","initialized":true,"mediaServerLogin":true`+kind+`}`)
		case path == "auth/jellyfin" && strings.Contains(string(raw), `"right"`):
			http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: token, Path: "/"})
			say(200, `{"id":7,"displayName":"Ann"}`)
		case path == "auth/plex" && string(raw) == `{"authToken":"plex-account"}`:
			http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: token, Path: "/"})
			say(200, `{"id":8,"plexUsername":"bo"}`)
		case path == "auth/jellyfin", path == "auth/plex":
			say(401, `{"message":"INVALID_CREDENTIALS"}`)
		case id == nil || id.Value != token:
			say(403, `{"status":403,"error":"You do not have permission to access this endpoint"}`)
		case path == "auth/me":
			say(200, `{"id":7}`)
		case path == "search" && r.URL.RawQuery == "page=1&query=the%20matrix%2B":
			say(200, `{"results":[{"id":1,"mediaType":"person","name":"Keanu"},`+film+`},{"id":1399,"mediaType":"tv","name":"Show","firstAirDate":"2011-04-17","posterPath":"//elsewhere/x.jpg","mediaInfo":{"status":4}}]}`)
		case path == "discover/trending":
			say(200, `{"results":[`+film+`}]}`)
		case path == "tv/1399":
			say(200, `{"id":1399,"name":"Show","firstAirDate":"2011-04-17","seasons":[{"seasonNumber":0,"episodeCount":5},{"seasonNumber":1,"episodeCount":10},{"seasonNumber":2,"episodeCount":10},{"seasonNumber":3,"episodeCount":10},{"seasonNumber":4,"episodeCount":0},{"seasonNumber":5,"episodeCount":1}],
"mediaInfo":{"status":4,"seasons":[{"seasonNumber":1,"status":5},{"seasonNumber":2,"status":1}],"requests":[{"status":1,"is4k":false,"seasons":[{"seasonNumber":2}]},{"status":3,"is4k":false,"seasons":[{"seasonNumber":3}]},{"status":1,"is4k":true,"seasons":[{"seasonNumber":5}]}]}}`)
		case path == "movie/603":
			say(200, film+`,"mediaInfo":{"status":3}}`)
		case path == "request" && r.Method == "POST":
			*asked = append(*asked, string(raw))
			if strings.Contains(string(raw), `"mediaId":9`) {
				say(403, `{"message":"Movie Quota exceeded."}`)
				return
			}
			say(201, `{"id":1}`)
		case path == "request" && r.URL.Query().Get("skip") == "20":
			say(200, `{"results":[`+strings.TrimSuffix(strings.Repeat(`{"status":1,"type":"movie","media":{"tmdbId":603}},`, 20), ",")+`]}`)
		case path == "request" && r.URL.Query().Get("requestedBy") == "7":
			say(200, `{"results":[{"status":2,"type":"movie","media":{"tmdbId":603,"status":5}},{"status":3,"type":"tv","media":{"tmdbId":1399,"status":1}},{"status":1,"type":"movie","media":{"tmdbId":404}}]}`)
		default:
			say(404, `{"message":"Not found."}`)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestSeerr(t *testing.T) {
	var asked []string
	fake := fakeSeerr(t, `,"mediaServerType":2,"localLogin":true`, &asked)
	l, err := openLocal(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{hub: newHub(), pins: map[string]*plexPin{}, local: l}
	app := httptest.NewServer(a.routes())
	defer app.Close()
	w := &world{t: t, base: app.URL}
	call := func(status int, path string, body any, want ...string) {
		t.Helper()
		got := string(w.call("", status, path, body, "Cookie", "mizly="+l.key))
		for _, one := range want {
			if !strings.Contains(got, one) {
				t.Errorf("%s: no %s in %s", path, one, got)
			}
		}
	}
	w.call("", 401, "/api/seerr", nil)
	call(400, "/api/seerr/find?q=x", nil, "Connect Seerr")
	typed := strings.TrimPrefix(fake.URL, "http://") + "/discover/movies"
	call(200, "/api/seerr", object{"address": typed}, `"ways":["jellyfin","local"]`, `"name":"Requests"`)
	call(400, "/api/seerr", object{"address": typed, "way": "plex"}, "doesn't take")
	call(400, "/api/seerr", object{"address": typed, "way": "jellyfin", "username": "ann", "password": "wrong"}, "didn't accept")
	call(400, "/api/seerr", object{"address": "127.0.0.1:9"}, "No Seerr answered")
	call(200, "/api/seerr", object{"address": typed, "way": "jellyfin", "username": "ann", "password": "right"})
	if c := l.has.Connections; len(c) != 1 || c[0].URL != fake.URL || c[0].Token != token || c[0].UserID != "7" || c[0].Account != "Ann" {
		t.Fatalf("%+v", c)
	}
	call(200, "/api/seerr", nil, `"name":"Requests"`)
	call(200, "/api/home", nil, `"servers":0`) // it isn't a media server

	var found struct{ Items []Wish }
	json.Unmarshal(w.call("", 200, "/api/seerr/find?q=the+matrix%2B", nil, "Cookie", "mizly="+l.key), &found)
	if got := fmt.Sprintf("%+v", found.Items); got != "[{ID:603 Kind:movie Title:The Matrix Year:1999 Poster:https://image.tmdb.org/t/p/w342/a-b.jpg Wide: Overview:Neo State: Seasons:[]} {ID:1399 Kind:show Title:Show Year:2011 Poster: Wide: Overview: State:partly Seasons:[]}]" {
		t.Error(got)
	}
	call(200, "/api/seerr/find", nil, "The Matrix")
	call(200, "/api/seerr/title?kind=show&id=1399", nil, `"seasons":[{"number":1,"episodes":10,"state":"here"},{"number":2,"episodes":10,"state":"waiting"},{"number":3,"episodes":10,"state":""},{"number":5,"episodes":1,"state":""}]`)
	for _, bad := range []string{"kind=person&id=1", "kind=movie&id=-1", "kind=movie&id=x", "kind=../settings/main&id=1"} {
		call(400, "/api/seerr/title?"+bad, nil)
	}
	call(200, "/api/seerr/ask", object{"kind": "movie", "id": 603}, `"state":"coming"`)
	call(200, "/api/seerr/ask", object{"kind": "show", "id": 1399, "seasons": []int{3, 5}})
	call(400, "/api/seerr/ask", object{"kind": "show", "id": 1399}, "Choose a season")
	call(400, "/api/seerr/ask", object{"kind": "movie", "id": 9}, "Seerr says: Movie Quota exceeded")
	if len(asked) != 3 || asked[0] != `{"mediaId":603,"mediaType":"movie"}` || asked[1] != `{"mediaId":1399,"mediaType":"tv","seasons":[3,5]}` {
		t.Error(asked)
	}
	call(200, "/api/seerr/asked", nil, `"title":"The Matrix"`, `"state":"here"`, `"state":"declined"`, `"more":false`)
	call(200, "/api/seerr/asked?start=20", nil, `"title":"The Matrix"`, `"more":true`)

	l.has.Connections[0].Token = "old"
	a.visitors.forget("")
	call(400, "/api/seerr/find?q=x", nil, "run out")
}

// Somebody else's Seerr would make requests in their name, so sharing one gives nothing.
func TestSeerrIsNotShared(t *testing.T) {
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(object{"id": "x", "role": "member", "connections": []Connection{{ID: "s", Type: "seerr", Name: "Theirs", URL: "http://127.0.0.1:9", Token: token}}})
	}))
	defer auth.Close()
	at, _ := url.Parse(auth.URL)
	app := httptest.NewServer((&App{hub: newHub(), pins: map[string]*plexPin{}, auth: at}).routes())
	defer app.Close()
	w := &world{t: t, base: app.URL}
	if got := string(w.call("", 200, "/api/seerr", nil, "Cookie", "who=x")); strings.Contains(got, "Theirs") {
		t.Error(got)
	}
	w.call("", 400, "/api/seerr/asked", nil, "Cookie", "who=x")
}

// Overseerr only knows Plex, and doesn't say which kind of server it's for.
func TestSeerrWithPlex(t *testing.T) {
	fake := fakeSeerr(t, `,"localLogin":false`, nil)
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "[]") })) // an account without servers of its own
	defer plex.Close()
	defer func(was string) { plexClients = was }(plexClients)
	plexClients = plex.URL
	l, err := openLocal(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer((&App{hub: newHub(), local: l, pins: map[string]*plexPin{
		"good": {user: l.has.ID, token: "plex-account"}, "stranger": {user: l.has.ID, token: "other"}, "theirs": {user: "x", token: "plex-account"}}}).routes())
	defer app.Close()
	w := &world{t: t, base: app.URL}
	call := func(status int, key string) string {
		return string(w.call("", status, "/api/seerr", object{"address": fake.URL, "way": "plex", "key": key}, "Cookie", "mizly="+l.key))
	}
	if got := string(w.call("", 200, "/api/seerr", object{"address": fake.URL}, "Cookie", "mizly="+l.key)); !strings.Contains(got, `"ways":["plex"]`) {
		t.Error(got)
	}
	call(404, "theirs")
	if got := call(400, "stranger"); !strings.Contains(got, "didn't let that Plex account in") {
		t.Error(got)
	}
	call(200, "good")
	if c := l.has.Connections; len(c) != 1 || c[0].Account != "bo" || c[0].Token != token {
		t.Errorf("%+v", c)
	}
}
