package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDownloads(t *testing.T) {
	film := make([]byte, 700_000)
	for i := range film {
		film[i] = byte(i * i)
	}
	var mu sync.Mutex
	var told []string
	refuse, off, breaks, parts, base := false, false, 0, 0, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if off {
			panic(http.ErrAbortHandler)
		}
		switch p := r.URL.Path; {
		case strings.HasPrefix(p, "/Users/"):
			fmt.Fprintf(w, `{"Policy":{"EnableContentDownloading":%v}}`, !refuse)
		case p == "/Items/f1/Download":
			if breaks > 0 { // half of what's left, and then nothing
				breaks--
				var from int
				fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
				if from > 0 {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(film)-1, len(film)))
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(film)-from))
				if from > 0 {
					w.WriteHeader(206)
				}
				w.Write(film[from : from+(len(film)-from)/2])
				panic(http.ErrAbortHandler)
			}
			w.Header().Set("Content-Type", "video/x-matroska")
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(film)))
		case strings.HasSuffix(p, "/PlaybackInfo"):
			io.WriteString(w, `{"PlaySessionId":"p","MediaSources":[{"Id":"f1","TranscodingUrl":"/videos/f1/master.m3u8?x=1"}]}`)
		case p == "/videos/f1/master.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nmain.m3u8?y=2\n")
		case p == "/videos/f1/main.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:3,\nhls1/0.ts\n#EXTINF:3,\nhls1/1.ts\n#EXTINF:3,\n/videos/f1/hls1/2.ts\n#EXT-X-ENDLIST\n")
		case strings.HasPrefix(p, "/videos/f1/hls1/"):
			if parts++; parts == 2 {
				w.WriteHeader(500)
				return
			}
			io.WriteString(w, "part "+filepath.Base(p)+";")
		case strings.Contains(p, "/Images/"):
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, "\x89PNG\r\n\x1a\nposter")
		case strings.Contains(p, "/Subtitles/"):
			io.WriteString(w, "1\r\n00:00:01,500 --> 00:00:02,000\r\n<i>Hi</i> {there}\r\nyou\r\n\r\n")
		case strings.HasPrefix(p, "/Sessions/Playing"):
			raw, _ := io.ReadAll(r.Body)
			told = append(told, p+string(raw))
		case p == "/Items":
			io.WriteString(w, `{"Items":[{"Id":"f1","Type":"Movie","Name":"Film","OfficialRating":"PG","RunTimeTicks":1000000000,"MediaSources":[{"Id":"f1","Container":"mkv","Size":700000,"Bitrate":9000000,"DefaultAudioStreamIndex":2,"MediaStreams":[
{"Type":"Video","Codec":"hevc","Index":0},{"Type":"Audio","Codec":"dts","Index":1,"DisplayTitle":"One"},{"Type":"Audio","Codec":"aac","Index":2,"DisplayTitle":"Two"},{"Type":"Subtitle","Codec":"subrip","Index":3,"IsExternal":true,"DisplayTitle":"Beside"},{"Type":"Subtitle","Codec":"pgssub","Index":4,"DisplayTitle":"Inside"}]}]}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": server.URL, "token": "t", "userId": "u"})
	folder := t.TempDir()
	run := func() func() {
		a.shelf = openShelf(folder)
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.keepLoading(ctx); close(done) }()
		s := httptest.NewServer(a.routes())
		base = s.URL
		w := &world{t: t, base: s.URL}
		call = func(status int, path string, body any) string {
			t.Helper()
			return string(w.call("", status, path, body, "Cookie", "mizly="+a.local.key))
		}
		return func() { stop(); <-done; s.Close() }
	}
	stop := run()
	defer func() { stop() }()
	den := a.local.has.Connections[0].ID
	type list struct {
		Items []struct {
			Key, State, Why string
			Have, Size      int64
		}
	}
	until := func(state string) (l list) {
		t.Helper()
		for range 400 {
			json.Unmarshal([]byte(call(200, "/api/downloads", nil)), &l)
			if len(l.Items) == 1 && l.Items[0].State == state {
				return l
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("never %s: %+v", state, l)
		return
	}

	refuse = true
	if got := call(200, "/api/downloads/may?server="+den, nil); !strings.Contains(got, "doesn't let you download") {
		t.Error("it doesn't say so first:", got)
	}
	if got := call(400, "/api/downloads", object{"server": den, "id": "f1"}); !strings.Contains(got, "doesn't let you download") {
		t.Error(got)
	}
	refuse, breaks = false, 2
	if got := call(200, "/api/downloads/may?server="+den, nil); strings.Contains(got, "refused") {
		t.Error(got)
	}
	call(200, "/api/downloads", object{"server": den, "id": "f1"})
	call(200, "/api/downloads", object{"server": den, "id": "f1"}) // twice is once
	l := until("done")
	if l.Items[0].Size != int64(len(film)) {
		t.Errorf("%+v", l)
	}
	raw, _ := os.ReadFile(filepath.Join(folder, "downloads", l.Items[0].Key, "film.mkv"))
	if string(raw) != string(film) {
		t.Error("the film isn't whole", len(raw))
	}

	// The app starts again, without internet.
	stop()
	set := func(to bool) { mu.Lock(); off = to; mu.Unlock() }
	set(true)
	stop = run()
	if got := call(200, "/api/item?server="+den+"&id=f1", nil); !strings.Contains(got, `"title":"Film"`) || !strings.Contains(got, `"serverName":"Den"`) {
		t.Error(got)
	}
	call(200, "/poster?server="+den+"&id=f1", nil)
	call(200, "/api/downloads/"+l.Items[0].Key+"/picture?size=wide", nil)
	var play struct {
		Play, URL, How string
		Subs, Here     bool
		Pick           Pick
	}
	json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "f1", "can": []string{"everything", "home"}, "sub": "3"})), &play)
	if play.Pick.Audio != 2 || play.Pick.Sub != 0 || !play.Subs || !play.Here || play.How != "original" {
		t.Errorf("%+v", play)
	}
	res, err := http.DefaultClient.Do(func() *http.Request {
		r, _ := http.NewRequest("GET", base+play.URL, nil)
		r.Header.Set("Range", "bytes=1000-1999")
		return r
	}())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(got) != string(film[1000:2000]) {
		t.Error(res.StatusCode, len(got))
	}
	defer func(was bool) { canExtract = was }(canExtract)
	canExtract = false
	if got := call(200, "/play/"+play.Play+"/-/subs", nil); !strings.Contains(got, `Dialogue: 0,0:00:01.50,0:00:02.00,Default,,0,0,0,,{\i1}Hi{\i0} (there)\Nyou`) {
		t.Error(got)
	}
	json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "f1", "can": []string{"everything"}, "audio": "1", "sub": "4"})), &play)
	if play.Pick.Audio != 1 || play.Pick.Sub != 1 {
		t.Errorf("%+v", play)
	}
	call(200, "/api/ping/"+play.Play, object{"at": 40, "length": 100})
	call(200, "/api/stop/"+play.Play, object{"at": 42, "length": 100})
	if got := call(200, "/api/item?server="+den+"&id=f1", nil); !strings.Contains(got, `"resume":42`) {
		t.Error("forgot the place: " + got)
	}
	set(false)
	a.shelf.nudge()
	for range 200 {
		mu.Lock()
		n := len(told)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(told) != 1 || !strings.Contains(told[0], `/Stopped`) || !strings.Contains(told[0], `"PositionTicks":420000000`) {
		t.Error("the server has to hear it once it's back", told)
	}
	mu.Unlock()

	// Not for another profile, nor for a child it isn't for.
	a.shelf.mu.Lock()
	one := a.shelf.all[0]
	a.shelf.mu.Unlock()
	if a.shelf.find(&User{ID: "other"}, den, "f1") != nil || a.shelf.find(&User{ID: one.User, Kids: 7}, den, "f1") != nil || a.shelf.find(&User{ID: one.User, Kids: 10}, den, "f1") == nil {
		t.Error("the wrong people get it")
	}
	call(200, "/api/downloads/drop", object{"key": one.Key})
	if _, err := os.Stat(filepath.Join(folder, "downloads", one.Key)); err == nil {
		t.Error("the film is still there")
	}

	// A smaller one is made of pieces, and one that fails is asked for again.
	call(400, "/api/downloads", object{"server": den, "id": "f1", "kbps": 100})
	call(200, "/api/downloads", object{"server": den, "id": "f1", "kbps": 4000, "audio": "1"})
	l = until("done")
	raw, _ = os.ReadFile(filepath.Join(folder, "downloads", l.Items[0].Key, "film.ts"))
	if string(raw) != "part 0.ts;part 1.ts;part 2.ts;" || l.Items[0].Size != int64(len(raw)) {
		t.Errorf("%q %+v", raw, l)
	}
	json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "f1", "can": []string{"everything"}, "audio": "1"})), &play)
	if !play.Here || play.Pick.Audio != 1 || !strings.HasSuffix(play.URL, "/film.ts") {
		t.Errorf("%+v", play)
	}
	play.Here = false
	json.Unmarshal([]byte(call(200, "/api/play", object{"server": den, "id": "f1", "can": []string{"everything"}, "audio": "2"})), &play)
	if play.Here {
		t.Error("the other sound isn't in it, so the server has to play that")
	}
	// It goes with its profile.
	call(200, "/api/profiles/add", object{"name": "Ann"})
	if got := call(200, "/api/downloads", nil); strings.Contains(got, "Film") {
		t.Error(got)
	}
	a.local.mu.Lock()
	a.local.has.Others = nil
	a.local.mu.Unlock()
	a.sweep()
	if left, _ := os.ReadDir(filepath.Join(folder, "downloads")); len(left) != 0 {
		t.Error("still there", left)
	}
}

// A server that's away doesn't hold up what comes from another one.
func TestDownloadsGoOn(t *testing.T) {
	serve := func(away bool) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case away:
				panic(http.ErrAbortHandler)
			case r.URL.Path == "/Items/f1/Download":
				w.Header().Set("Content-Type", "video/x-matroska")
				io.WriteString(w, "a whole film")
			default:
				io.WriteString(w, "{}")
			}
		}))
	}
	gone, there := serve(true), serve(false)
	defer gone.Close()
	defer there.Close()
	a, _, _ := inApp(t, object{"type": "jellyfin", "name": "Gone", "url": gone.URL, "token": "t", "userId": "u"}, object{"type": "jellyfin", "name": "There", "url": there.URL, "token": "t", "userId": "u"})
	a.shelf = openShelf(t.TempDir())
	for n, c := range a.local.has.Connections {
		d := &download{Key: fmt.Sprint("k", n), User: a.local.has.ID, Server: c.ID, State: "waiting", File: "film.mkv", Item: &Item{Card: Card{ID: "f1", Poster: "f1"}}}
		os.MkdirAll(a.shelf.path(d, ""), 0o700)
		a.shelf.all = append(a.shelf.all, d)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.keepLoading(ctx); close(done) }()
	defer func() { stop(); <-done }()
	for range 100 {
		a.shelf.mu.Lock()
		first, second := a.shelf.all[0].State, a.shelf.all[1].State
		a.shelf.mu.Unlock()
		if second == "done" {
			if first == "done" || first == "failed" {
				t.Fatal("the one that's away is ", first)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("it waits for the server that's away")
}
