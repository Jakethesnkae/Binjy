package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type profilesSeen struct {
	Locked   bool
	Profiles []struct {
		ID, Name string
		PIN, Now bool
	}
	Known []struct{ Type, Name, Address string }
}

func (p profilesSeen) id(name string) string {
	for _, one := range p.Profiles {
		if one.Name == name {
			return one.ID
		}
	}
	return ""
}

func openProfiles(t *testing.T, folder string) (*App, func(status int, path string, body any) string, func() profilesSeen) {
	l, err := openLocal(folder, "")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{hub: newHub(), local: l, pins: map[string]*plexPin{}}
	s := httptest.NewServer(a.routes())
	t.Cleanup(s.Close)
	w := &world{t: t, base: s.URL}
	w.call("", 401, "/api/profiles", nil)
	call := func(status int, path string, body any) string {
		t.Helper()
		return string(w.call("", status, path, body, "Cookie", "mizly="+l.key))
	}
	return a, call, func() (p profilesSeen) {
		t.Helper()
		json.Unmarshal([]byte(call(200, "/api/profiles", nil)), &p)
		return p
	}
}

func TestProfiles(t *testing.T) {
	folder := t.TempDir()
	a, call, seen := openProfiles(t, folder)
	if p := seen(); p.Locked || len(p.Profiles) != 1 || !p.Profiles[0].Now {
		t.Errorf("%+v", p)
	}
	first := a.local.has.ID
	a.local.ask("POST", "connections", "", object{"add": object{"type": "jellyfin", "name": "Den", "url": "http://den", "token": token, "userId": "u1"}}, nil)
	a.visitors.forget("")
	call(200, "/api/prefs", object{"theme": "black"})
	call(400, "/api/profiles/edit", object{"name": "Jay", "pin": "12"})
	call(200, "/api/profiles/edit", object{"name": "Jay", "pin": "1234"})
	call(400, "/api/profiles/add", object{"name": " "})
	call(200, "/api/profiles/add", object{"name": "Kid"})
	p := seen()
	if len(p.Profiles) != 2 || p.id("Jay") != first || p.Locked || a.local.has.Name != "Kid" || len(p.Known) != 1 || p.Known[0].Name != "Den" {
		t.Errorf("%+v", p)
	}
	if got := call(200, "/api/connections", nil) + call(200, "/api/prefs", nil); strings.Contains(got, "Den") || strings.Contains(got, "black") {
		t.Error("the new one sees the other's things: " + got)
	}
	if got := call(200, "/api/auth/get-session", nil); !strings.Contains(got, `"name":"Kid"`) {
		t.Error(got)
	}
	call(400, "/api/profiles/remove", object{"id": first}) // not somebody else's
	call(400, "/api/profiles/open", object{"id": first})
	call(400, "/api/profiles/open", object{"id": first, "pin": "4321"})
	call(200, "/api/profiles/open", object{"id": first, "pin": "1234"})
	if got := call(200, "/api/connections", nil) + call(200, "/api/prefs", nil); !strings.Contains(got, "Den") || !strings.Contains(got, "black") {
		t.Error(got)
	}
	raw, _ := os.ReadFile(a.local.file)
	if strings.Contains(string(raw), "Kid") {
		t.Error("what the device keeps must be locked")
	}

	a, call, seen = openProfiles(t, folder) // the next start
	if p := seen(); !p.Locked || len(p.Profiles) != 2 || p.Profiles[0].Now || p.Profiles[1].Now || len(p.Known) > 0 {
		t.Errorf("%+v", p)
	}
	for _, path := range []string{"/api/home", "/api/connections", "/api/prefs"} {
		call(401, path, nil)
	}
	call(401, "/api/profiles/edit", object{"name": "x"})
	call(401, "/api/profiles/add", object{"name": "x"})
	if got := call(200, "/api/auth/get-session", nil); !strings.Contains(got, `"user":null`) {
		t.Error(got)
	}
	for range 5 {
		call(400, "/api/profiles/open", object{"id": first, "pin": "0000"})
	}
	if got := call(400, "/api/profiles/open", object{"id": first, "pin": "1234"}); !strings.Contains(got, "Too many") {
		t.Error(got)
	}
	a, call, seen = openProfiles(t, folder) // starting again gives no new tries
	if got := call(400, "/api/profiles/open", object{"id": first, "pin": "1234"}); !strings.Contains(got, "Too many") {
		t.Error(got)
	}
	a.local.has.WrongAt = time.Now().Add(-time.Minute)
	call(200, "/api/profiles/open", object{"id": first, "pin": "1234"})
	call(200, "/api/home", nil)

	a, call, seen = openProfiles(t, folder)
	call(200, "/api/profiles/remove", object{"id": first}) // a forgotten PIN
	if p := seen(); p.Locked || len(p.Profiles) != 1 || !p.Profiles[0].Now || p.Profiles[0].Name != "Kid" {
		t.Errorf("%+v", p)
	}
	call(200, "/api/profiles/remove", object{"id": a.local.has.ID})
	if p := seen(); len(p.Profiles) != 1 || p.Profiles[0].Name != "" || len(a.local.has.Connections) > 0 {
		t.Errorf("%+v", p)
	}
}

func TestPlexHome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"m1"}}`)
	}))
	defer server.Close()
	plexCom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := r.Header.Get("X-Plex-Token")
		switch r.URL.Path {
		case "/api/v2/home/users":
			io.WriteString(w, `{"id":1,"users":[{"uuid":"a1","title":"Jay","protected":false},{"uuid":"k1","title":"Kid","protected":true},{"uuid":"n1","title":"Nobody","protected":false},{"uuid":"o1","title":"Off","protected":false}]}`)
		case "/api/v2/home/users/k1/switch", "/api/v2/home/users/n1/switch", "/api/v2/home/users/o1/switch":
			id := strings.Split(r.URL.Path, "/")[5]
			if r.Method != "POST" || who != "jay" || id == "k1" && r.URL.Query().Get("pin") != "1234" {
				w.WriteHeader(403)
				return
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"authToken":"as-`+id+`"}`)
		case "/api/v2/resources":
			at := map[string]string{"as-k1": server.URL, "as-o1": "http://127.0.0.1:9"}[who]
			if at == "" {
				io.WriteString(w, "[]")
				return
			}
			io.WriteString(w, `[{"name":"Den","provides":"server","clientIdentifier":"m1","accessToken":"den-for-`+who+`","presence":true,"connections":[{"uri":"`+at+`","local":true}]}]`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer plexCom.Close()
	defer func(was string) { plexClients = was }(plexClients)
	plexClients = plexCom.URL
	a, call, seen := openProfiles(t, t.TempDir())
	first := a.local.has.ID
	a.pins["key"] = &plexPin{user: first, token: "jay", client: "c"}
	if got := call(200, "/api/profiles/plex/key", nil); !strings.Contains(got, `{"uuid":"k1","title":"Kid","protected":true}`) || strings.Contains(got, `"jay"`) {
		t.Error(got)
	}
	call(400, "/api/profiles/plex", object{"key": "key", "id": "k1"})
	if got := call(400, "/api/profiles/plex", object{"key": "key", "id": "k1", "pin": "0000"}); !strings.Contains(got, "isn't right") {
		t.Error(got)
	}
	if got := call(400, "/api/profiles/plex", object{"key": "key", "id": "n1"}); !strings.Contains(got, "can't use any Plex server") {
		t.Error(got)
	}
	call(400, "/api/profiles/plex", object{"key": "key", "id": "o1"}) // its only server is off
	if p := seen(); len(p.Profiles) != 1 || p.Locked || a.local.has.ID != first {
		t.Errorf("%+v", p)
	}
	call(200, "/api/profiles/plex", object{"key": "key", "id": "k1", "pin": "1234"})
	if h := a.local.has; h.Name != "Kid" || len(h.Connections) != 1 || h.Connections[0].Token != "den-for-as-k1" || len(h.PIN) == 0 || len(h.Others) != 1 {
		t.Errorf("%+v", h)
	}
	call(200, "/api/profiles/open", object{"id": first})
	call(400, "/api/profiles/open", object{"id": seen().id("Kid"), "pin": "9999"})
	call(200, "/api/profiles/open", object{"id": seen().id("Kid"), "pin": "1234"})
}
