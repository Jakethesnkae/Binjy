package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWatchlist(t *testing.T) {
	saved := map[string]bool{"5d77": true, "gone": true} // on the Plex account
	favorite, many, gone, asked := false, false, false, []string{}
	var mu sync.Mutex
	var looked []string // at the server
	plexCom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/v2/resources" {
			io.WriteString(w, "[]")
			return
		}
		if r.Header.Get("X-Plex-Token") != "whole-account" {
			w.WriteHeader(401)
			return
		}
		switch key := r.URL.Query().Get("ratingKey"); r.URL.Path {
		case "/api/v2/user":
			io.WriteString(w, `{"uuid":"u-1","title":"Ann"}`)
		case "/library/sections/watchlist/all":
			titles := []string{}
			for id, title := range map[string]string{"5d77": "Film", "gone": "Elsewhere"} {
				if saved[id] {
					titles = append(titles, `{"type":"movie","ratingKey":"`+id+`","guid":"plex://movie/`+id+`","title":"`+title+`","year":2020,"thumb":"https://pictures/x.jpg"}`)
				}
			}
			slices.Sort(titles)
			if many { // the first page is full, and the two from above are on the next
				if r.URL.Query().Get("X-Plex-Container-Start") == "0" {
					titles = nil
					for n := range laterPage {
						titles = append(titles, fmt.Sprintf(`{"type":"movie","ratingKey":"x%d","guid":"plex://movie/x%d","title":"Film %d"}`, n, n, n))
					}
				} else if r.URL.Query().Get("X-Plex-Container-Start") != "200" {
					t.Error("it goes on at", r.URL.Query().Get("X-Plex-Container-Start"))
				}
			}
			io.WriteString(w, plexBox("Metadata", strings.Join(titles, ",")))
		case "/actions/addToWatchlist", "/actions/removeFromWatchlist":
			if r.Method != "PUT" {
				t.Error("Plex only takes PUT here")
			}
			saved[key] = strings.Contains(r.URL.Path, "add")
		case "/library/metadata/5d77/userState":
			if saved["5d77"] {
				io.WriteString(w, `{"MediaContainer":{"UserState":{"watchlistedAt":1700000000}}}`)
			} else {
				io.WriteString(w, `{"MediaContainer":{"UserState":{"viewCount":0}}}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer plexCom.Close()
	defer func(a, b, c, d string) { plexTV, plexClients, plexDiscover, plexMetadata = a, b, c, d }(plexTV, plexClients, plexDiscover, plexMetadata)
	plexTV, plexClients, plexDiscover, plexMetadata = plexCom.URL, plexCom.URL, plexCom.URL, plexCom.URL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/library/") {
			mu.Lock()
			looked = append(looked, r.URL.Path)
			mu.Unlock()
		}
		film := `{"type":"movie","ratingKey":"7","guid":"plex://movie/5d77","title":"Film","year":2020}`
		switch {
		case gone && r.URL.Path == "/library/metadata/7":
			w.WriteHeader(404)
		case gone && r.URL.Query().Get("guid") == "plex://movie/5d77":
			io.WriteString(w, plexBox("Metadata", strings.Replace(film, `"7"`, `"70"`, 1)))
		case r.URL.Path == "/library/all" && r.URL.Query().Get("guid") != "plex://movie/5d77":
			io.WriteString(w, `{"MediaContainer":{"size":0}}`)
		case r.URL.Path == "/library/metadata/8":
			io.WriteString(w, plexBox("Metadata", `{"type":"movie","ratingKey":"8","guid":"local://8","title":"Home video"}`))
		case r.URL.Path == "/library/all", r.URL.Path == "/library/metadata/7":
			io.WriteString(w, plexBox("Metadata", film))
		case strings.HasSuffix(r.URL.Path, "/UserFavoriteItems/f1"):
			favorite = r.Method == "POST"
			io.WriteString(w, "{}")
		case r.URL.Path == "/Items" && (favorite || r.URL.Query().Get("Ids") != ""):
			io.WriteString(w, `{"Items":[{"Id":"f1","Type":"Movie","Name":"Fav","UserData":{"IsFavorite":`+map[bool]string{true: "true", false: "false"}[favorite]+`}}]}`)
		default:
			io.WriteString(w, `{"Items":[]}`)
		}
	}))
	defer server.Close()
	l, err := openLocal(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{hub: newHub(), local: l, pins: map[string]*plexPin{"yes": {user: l.has.ID, token: "whole-account"}}}
	app := httptest.NewServer(a.routes())
	defer app.Close()
	w := &world{t: t, base: app.URL}
	call := func(status int, path string, body any) string {
		t.Helper()
		return string(w.call("", status, path, body, "Cookie", "mizly="+l.key))
	}
	for _, c := range []object{{"type": "plex", "name": "Den", "url": server.URL, "token": token}, {"type": "jellyfin", "name": "Attic", "url": server.URL, "token": token, "userId": "u1"}} {
		l.ask("POST", "connections", "", object{"add": c}, nil)
	}
	a.visitors.forget("")
	plex, jellyfin := l.has.Connections[0].ID, l.has.Connections[1].ID
	mark := func(what, server, id string) object {
		return object{"what": what, "items": []object{{"server": server, "id": id}}}
	}
	type list struct {
		Items     []Card
		Missing   []Later
		Errors    []Problem
		Plex      bool
		Account   string
		Favorites bool
		Saved     bool
	}
	read := func(path string) (d list) {
		t.Helper()
		json.Unmarshal([]byte(call(200, path, nil)), &d)
		return d
	}
	if d := read("/api/watchlist"); len(d.Items)+len(d.Missing)+len(d.Errors) > 0 || !d.Plex || !d.Favorites || d.Account != "" {
		t.Errorf("%+v", d)
	}
	if got := call(400, "/api/mark", mark("save", plex, "7")); !strings.Contains(got, "Connect your Plex account") {
		t.Error(got)
	}
	call(200, "/api/mark", mark("save", jellyfin, "f1"))
	if d := read("/api/watchlist"); len(d.Items) != 1 || d.Items[0].Title != "Fav" || d.Items[0].Server != jellyfin {
		t.Errorf("%+v", d)
	}
	if !read("/api/saved?server=" + jellyfin + "&id=f1").Saved {
		t.Error("a favorite is on the watchlist")
	}
	call(200, "/api/mark", mark("unsave", jellyfin, "f1"))

	call(200, "/api/watchlist/plex", object{"key": "yes"})
	if c := l.has.Connections[2]; c.Type != "plexaccount" || c.Token != "whole-account" || c.Account != "Ann" {
		t.Errorf("%+v", c)
	}
	d := read("/api/watchlist")
	if len(d.Items) != 1 || d.Items[0].ID != "7" || d.Items[0].Server != plex || len(d.Missing) != 1 || d.Missing[0] != (Later{"gone", "movie", "Elsewhere", "2020", "https://pictures/x.jpg"}) || d.Account == "" {
		t.Errorf("%+v", d)
	}
	many = true
	if d := read("/api/watchlist"); len(d.Items) != 1 || len(d.Missing) != laterPage+1 {
		t.Errorf("a long list has %d and %d", len(d.Items), len(d.Missing))
	}
	many = false
	looked = nil
	if d := read("/api/watchlist"); len(d.Items) != 1 || len(d.Missing) != 1 || !slices.Equal(looked, []string{"/library/metadata/7"}) {
		t.Errorf("it's known where they are: %+v %q", d, looked)
	}
	gone = true // the server has it under another number now
	if d := read("/api/watchlist"); len(d.Items) != 1 || d.Items[0].ID != "70" {
		t.Errorf("%+v", d)
	}
	gone = false
	call(200, "/api/watchlist/drop", object{"id": "gone"})
	call(400, "/api/watchlist/drop", object{"id": "../x"})
	call(200, "/api/mark", mark("unsave", plex, "7"))
	if saved["gone"] || saved["5d77"] || read("/api/saved?server="+plex+"&id=7").Saved {
		t.Error(saved)
	}
	call(200, "/api/mark", mark("save", plex, "7"))
	if !saved["5d77"] || !read("/api/saved?server="+plex+"&id=7").Saved {
		t.Error(saved)
	}
	if got := call(400, "/api/mark", mark("save", plex, "8")); !strings.Contains(got, "doesn't recognize") {
		t.Error(got)
	}
	if got := call(200, "/api/home", nil); !strings.Contains(got, `"servers":2`) || strings.Contains(got, "whole-account") {
		t.Error(got)
	}
}
