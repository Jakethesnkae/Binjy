package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFollow(t *testing.T) {
	var many, seen atomic.Int32
	many.Store(2)
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		episode := func(n int) string {
			return fmt.Sprintf(`{"Id":"e%d","Type":"Episode","Name":"Part %d","SeriesName":"Show","SeriesId":"s1","ParentIndexNumber":1,"IndexNumber":%d,"RunTimeTicks":1000000000,"UserData":{"Played":%t},"MediaSources":[{"Id":"e","Container":"mp4","Size":8,"MediaStreams":[{"Type":"Video","Index":0,"Codec":"h264"},{"Type":"Audio","Index":1,"Codec":"aac"}]}]}`, n, n, n, n <= int(seen.Load()))
		}
		switch p := r.URL.Path; {
		case p == "/Shows/s1/Episodes":
			all := []string{}
			for n := range many.Load() {
				all = append(all, episode(int(n)+1))
			}
			io.WriteString(w, `{"Items":[`+strings.Join(all, ",")+`]}`)
		case p == "/Items" && r.URL.Query().Get("Ids") == "s1":
			io.WriteString(w, `{"Items":[{"Id":"s1","Type":"Series","Name":"Show"}]}`)
		case p == "/Items":
			io.WriteString(w, `{"Items":[`+episode(int(r.URL.Query().Get("Ids")[1]-'0'))+`]}`)
		case strings.HasSuffix(p, "/Download"):
			w.Header().Set("Content-Type", "video/mp4")
			io.WriteString(w, "12345678")
		case p == "/Users/u":
			io.WriteString(w, `{}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer jelly.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"})
	a.shelf = openShelf(t.TempDir())
	s := httptest.NewServer(a.routes())
	defer s.Close()
	world := &world{t: t, base: s.URL}
	call = func(status int, path string, body any) string {
		t.Helper()
		return string(world.call("", status, path, body, "Cookie", "mizly="+a.local.key))
	}
	den := a.local.has.Connections[0].ID
	have := func() (out string) {
		var d struct {
			Items []struct {
				Item  Card
				State string
				Auto  bool
			}
			Follows []object
		}
		json.Unmarshal([]byte(call(200, "/api/downloads", nil)), &d)
		for _, i := range d.Items {
			out += fmt.Sprintf("%s %s %t, ", i.Item.ID, i.State, i.Auto)
		}
		return out + fmt.Sprint(len(d.Follows))
	}
	call(400, "/api/downloads/follow", object{"server": den, "id": "e1", "on": true}) // not a show
	call(200, "/api/downloads/follow", object{"server": den, "id": "s1", "on": true})
	if got := call(200, "/api/downloads/check", object{}); !strings.Contains(got, `"added":0`) || have() != "1" {
		t.Error("what was there before isn't new: " + have())
	}
	many.Store(3)
	call(200, "/api/downloads/check", object{})
	call(200, "/api/downloads/hold", object{"hold": true})
	go a.keepLoading(t.Context())
	if time.Sleep(200 * time.Millisecond); have() != "e3 waiting true, 1" {
		t.Error("it should wait for Wi-Fi: " + have())
	}
	call(200, "/api/downloads/hold", object{"hold": false})
	for range 200 {
		if have() == "e3 done true, 1" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if have() != "e3 done true, 1" {
		t.Fatal(have(), call(200, "/api/downloads", nil))
	}
	call(200, "/api/downloads/check", object{})
	if have() != "e3 done true, 1" {
		t.Error("only once: " + have())
	}
	// Watched: a day later it goes
	seen.Store(3)
	call(200, "/api/downloads/check", object{})
	if have() != "e3 done true, 1" {
		t.Error("too soon: " + have())
	}
	about := a.shelf.path(a.shelf.all[0], "about.json")
	os.Chtimes(about, time.Time{}, time.Now().Add(-25*time.Hour))
	call(200, "/api/downloads/check", object{})
	if have() != "1" {
		t.Error("it should have gone: " + have())
	}
	if again := openShelf(strings.TrimSuffix(a.shelf.folder, "downloads")); len(again.follows) != 1 || again.follows[0].Title != "Show" || len(again.follows[0].Known) != 3 {
		t.Errorf("%+v", again.follows)
	}
	// One that somebody asked for only goes when they want that
	call(200, "/api/downloads", object{"server": den, "id": "e1"})
	for range 200 {
		if have() == "e1 done false, 1" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	a.shelf.mu.Lock()
	one := a.shelf.all[0]
	one.At = &Place{At: 95, Length: 100}
	a.shelf.keep(one)
	a.shelf.mu.Unlock()
	os.Chtimes(a.shelf.path(one, "about.json"), time.Time{}, time.Now().Add(-25*time.Hour))
	if call(200, "/api/downloads/check", object{}); have() != "e1 done false, 1" {
		t.Error("it should stay: " + have())
	}
	if call(200, "/api/downloads/check", object{"watched": true}); have() != "1" {
		t.Error("it should have gone: " + have())
	}
	call(200, "/api/downloads/follow", object{"server": den, "id": "s1", "on": false})
	many.Store(4)
	seen.Store(0)
	if call(200, "/api/downloads/check", object{}); have() != "0" {
		t.Error(have())
	}
}

func TestSecondLanguage(t *testing.T) {
	for line, want := range map[string]string{
		"Dialogue: 0,0:00:01.00,0:00:02.00,Sign,,0,0,0,,{\\an8\\c&HFF&}Hello, {\\i1}you{\\i0}\r\n": "Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Hello, you\n",
		"Dialogue: 0,0:00:01.00,0:00:02.00,Sign,,0,0,0,,{\\p1}m 0 0 l 1 1\n":                       "",
		"Dialogue: 0,0:00:01.00\n": "", "Style: Sign,Arial\n": "", "": "",
	} {
		if got := string(plainLine([]byte(line))); got != want {
			t.Errorf("%q: %q", line, got)
		}
	}
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case p == "/Items":
			io.WriteString(w, `{"Items":[{"Id":"g1","Type":"Movie","Name":"Kind","MediaSources":[{"Id":"src","Container":"mkv","MediaStreams":[{"Type":"Subtitle","Index":2,"Codec":"subrip","Language":"eng"},{"Type":"Subtitle","Index":3,"Codec":"subrip","Language":"spa"},{"Type":"Subtitle","Index":4,"Codec":"pgssub"}]}]}]}`)
		case strings.HasSuffix(p, "/PlaybackInfo"):
			io.WriteString(w, `{"PlaySessionId":"p","MediaSources":[{"Id":"src","SupportsDirectPlay":true}]}`)
		case p == "/Videos/g1/src/Subtitles/3/0/Stream.srt":
			io.WriteString(w, "1\n00:00:01,000 --> 00:00:02,000\n<i>Hola</i>\n\n2\n00:00:03,000 --> 00:00:04,000\nAdiós\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer jelly.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"})
	den := a.local.has.Connections[0].ID
	if got := call(200, "/api/item?server="+den+"&id=g1", nil); strings.Count(got, `"also":true`) != 2 {
		t.Error("pictures can't: " + got)
	}
	var p struct{ Play string }
	json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "g1", "sub": "2"})), &p)
	got := call(200, "/play/"+p.Play+"/-/second/3", nil)
	if !strings.Contains(got, ",0,8,10,10,10,1\n") || strings.Count(got, "Dialogue: ") != 2 || !strings.Contains(got, ",Default,,0,0,0,,Hola\n") || !strings.Contains(got, "Adiós") {
		t.Error(got)
	}
	call(400, "/play/"+p.Play+"/-/second/4", nil)
}
