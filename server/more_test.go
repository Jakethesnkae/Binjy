package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestMore(t *testing.T) {
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		film := `{"Id":"g1","Type":"Movie","Name":"Kind","OfficialRating":"G"}`
		switch {
		case r.URL.Path == "/Items/a1/Similar", r.URL.Path == "/Items" && (q.Get("Person") == "Ann Lee" || q.Get("ParentId") == "set1"), r.URL.Path == "/Playlists/list1/Items":
			io.WriteString(w, `{"Items":[`+film+`,{"Id":"r1","Type":"Movie","Name":"Grim","OfficialRating":"R"},{"Id":"m1","Type":"Audio","Name":"A song"}]}`)
		case r.URL.Path == "/Items" && q.Get("IncludeItemTypes") == "BoxSet":
			io.WriteString(w, `{"Items":[{"Id":"set1","Name":"Harbor Saga","ChildCount":3}]}`)
		case r.URL.Path == "/Items" && q.Get("IncludeItemTypes") == "Playlist":
			io.WriteString(w, `{"Items":[{"Id":"list1","Name":"Friday","MediaType":"Video","ChildCount":1},{"Id":"list2","Name":"Songs","MediaType":"Audio"}]}`)
		case r.URL.Path == "/Items/a1/SpecialFeatures":
			io.WriteString(w, `[{"Id":"x1","Name":"The pier at night","ExtraType":"DeletedScene"},{"Id":"x2","Name":"Its song","ExtraType":"ThemeSong"}]`)
		default:
			io.WriteString(w, `{"Items":[]}`)
		}
	}))
	defer jelly.Close()
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, film := r.URL.Query(), `{"ratingKey":"7","type":"movie","title":"Seven","year":1995,"contentRating":"R"}`
		switch p := r.URL.Path; {
		case p == "/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie","title":"Movies"},{"key":"2","type":"show","title":"Shows"}]}}`)
		case p == "/library/metadata/5":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"5","type":"movie","title":"Itself","Extras":{"Metadata":[{"ratingKey":"51","title":"Trailer 1","subtype":"trailer"},{"ratingKey":"52","title":"Making it","subtype":"behindTheScenes"}]}}]}}`)
		case p == "/library/metadata/5/related":
			io.WriteString(w, `{"MediaContainer":{"Hub":[{"type":"movie","Metadata":[{"ratingKey":"5","type":"movie","title":"Itself"},`+film+`]},{"type":"movie","Metadata":[`+film+`]}]}}`)
		case p == "/hubs/search":
			io.WriteString(w, `{"MediaContainer":{"Hub":[{"type":"actor","Directory":[{"tag":"Ann Lee","id":44},{"tag":"Ann Leeson","id":45}]}]}}`)
		case p == "/library/sections/1/all" && q.Get("actor") == "44":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[`+film+`]}}`)
		case p == "/library/sections/1/collections":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"90","type":"collection","subtype":"movie","title":"Harbor Saga","childCount":"2","thumb":"/library/collections/90/composite/17"}]}}`)
		case p == "/playlists" && q.Get("playlistType") == "video":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"91","type":"playlist","playlistType":"video","title":"Friday","leafCount":1,"composite":"/playlists/91/composite/18"}]}}`)
		case p == "/library/collections/90/children", p == "/playlists/91/items":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[`+film+`]}}`)
		default:
			io.WriteString(w, `{"MediaContainer":{}}`)
		}
	}))
	defer plex.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"}, object{"type": "plex", "name": "Attic", "url": plex.URL, "token": "t"})
	den, attic := a.local.has.Connections[0].ID, a.local.has.Connections[1].ID
	names := func(path string) string {
		var d struct {
			Items  []Card
			Errors []Problem
		}
		json.Unmarshal([]byte(call(200, "/api/more?"+path, nil)), &d)
		out := ""
		for _, i := range d.Items {
			out += i.ServerName + " " + i.Kind + " " + i.Title + " " + i.Sub + " " + i.Poster + ", "
		}
		for _, e := range d.Errors {
			out += e.Error
		}
		return regexp.MustCompile(` +`).ReplaceAllString(out, " ")
	}
	for path, want := range map[string]string{
		"what=like&server=" + den + "&id=a1":         "Den movie Kind g1, Den movie Grim r1, ",
		"what=like&server=" + attic + "&id=5":        "Attic movie Seven 1995 7, ",
		"what=extras&server=" + den + "&id=a1":       "Den extra The pier at night Deleted scene x1, ",
		"what=extras&server=" + attic + "&id=5":      "Attic extra Making it Behind the scenes 52, ",
		"what=person&name=Ann+Lee":                   "Den movie Kind g1, Den movie Grim r1, Attic movie Seven 1995 7, ",
		"what=collections":                           "Den collection Harbor Saga 3 titles set1, Attic collection Harbor Saga 2 titles drawn-collection-90-17, ",
		"what=playlists":                             "Den playlist Friday 1 title list1, Attic playlist Friday 1 title drawn-playlist-91-18, ",
		"what=collection&server=" + den + "&id=set1": "Den movie Kind g1, Den movie Grim r1, ",
		"what=playlist&server=" + den + "&id=list1":  "Den movie Kind g1, Den movie Grim r1, ",
		"what=collection&server=" + attic + "&id=90": "Attic movie Seven 1995 7, ",
		"what=playlist&server=" + attic + "&id=91":   "Attic movie Seven 1995 7, ",
	} {
		if got := names(path); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
	for _, path := range []string{"what=like&server=" + den + "&id=../x", "what=like&server=" + den, "what=anything", "what=person"} {
		call(400, "/api/more?"+path, nil)
	}
	if got := (&Plex{}).Picture("drawn-playlist-91-18", ""); !strings.Contains(got, "url=%2Fplaylists%2F91%2Fcomposite%2F18") {
		t.Error(got)
	}
	call(200, "/api/profiles/kids", object{"age": 10, "pin": "1234"})
	if got := names("what=person&name=Ann+Lee"); got != "Den movie Kind g1, " {
		t.Error("a child sees " + got)
	}
	if got := names("what=collections"); got != "" {
		t.Error("a child sees " + got)
	}
}

func TestQuickConnect(t *testing.T) {
	approved, on := false, true
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch r.Method + r.URL.Path {
		case "GET/System/Info/Public":
			io.WriteString(w, `{"ServerName":"Den","Version":"10.11"}`)
		case "POST/QuickConnect/Initiate":
			if !on {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"Secret":"hidden","Code":"123456","Authenticated":false}`)
		case "GET/QuickConnect/Connect":
			if r.URL.Query().Get("secret") != "hidden" {
				t.Error("which code is this about?")
			}
			json.NewEncoder(w).Encode(object{"Authenticated": approved})
		case "POST/Users/AuthenticateWithQuickConnect":
			if string(raw) != `{"Secret":"hidden"}` {
				t.Errorf("%s", raw)
			}
			io.WriteString(w, `{"AccessToken":"tok","User":{"Id":"u1","Name":"jake"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer jelly.Close()
	a, _, call := inApp(t)
	var d struct{ Key, Code, Name string }
	raw := call(200, "/api/connect/quick", object{"address": jelly.URL})
	json.Unmarshal([]byte(raw), &d)
	if d.Code != "123456" || d.Name != "Den" || strings.Contains(raw, "hidden") {
		t.Fatal(raw)
	}
	if got := call(200, "/api/connect/quick/"+d.Key, nil); !strings.Contains(got, `"approved":false`) || len(a.local.has.Connections) > 0 {
		t.Error("nobody approved it yet: " + got)
	}
	approved = true
	if got := call(200, "/api/connect/quick/"+d.Key, nil); !strings.Contains(got, `"name":"Den"`) || len(a.local.has.Connections) != 1 || a.local.has.Connections[0].Token != "tok" {
		t.Error(got)
	}
	call(400, "/api/connect/quick/"+d.Key, nil) // once
	on = false
	if got := call(400, "/api/connect/quick", object{"address": jelly.URL}); !strings.Contains(got, "turned off") {
		t.Error(got)
	}
}

func TestPeople(t *testing.T) {
	hidden := false
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Users/Public" || hidden {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `[{"Name":"Ann","Id":"secret","HasPassword":true},{"Name":"Kids","HasPassword":false},{"Name":""}]`)
	}))
	defer jelly.Close()
	_, _, call := inApp(t)
	if got := strings.TrimSpace(call(200, "/api/connect/people", object{"address": jelly.URL})); got != `{"people":[{"name":"Ann","open":false},{"name":"Kids","open":true}]}` {
		t.Error(got)
	}
	call(400, "/api/connect/people", object{"address": "192.168.1.20:8096"}) // only as it was found, never guessed
	hidden = true
	call(502, "/api/connect/people", object{"address": jelly.URL})
}

// A screen with many dots gets a picture with more in it, and the usual sizes stay what they were.
func TestSharperPictures(t *testing.T) {
	for _, on := range []Adapter{&Plex{}, &EmbyFamily{}} {
		for _, size := range []string{"", "wide", "card", "still"} {
			width := regexp.MustCompile(`(?i)width=(\d+)`)
			usual, sharp := width.FindStringSubmatch(on.Picture("7", size)), width.FindStringSubmatch(on.Picture("7", size+"2"))
			a, _ := strconv.Atoi(usual[1])
			b, _ := strconv.Atoi(sharp[1])
			if want := map[string]int{"": 300, "wide": 1280}[size]; want != 0 && a != want || b <= a || b > 1920 {
				t.Errorf("%T %q: %d, then %d", on, size, a, b)
			}
		}
	}
}
