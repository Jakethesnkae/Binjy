package main

// What a stranger with an account, or a server they made up, must not be able to do.

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestHugeAnswer(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		defer z.Close()
		io.WriteString(z, `{"ServerName":"`)
		for range 2 * mostAnswer >> 20 {
			if _, err := z.Write(bytes.Repeat([]byte("a"), 1<<20)); err != nil {
				return
			}
		}
	}))
	defer s.Close()
	var info struct{ ServerName string }
	if err := fetch(context.Background(), anywhere, "GET", s.URL, nil, nil, &info); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Error(err)
	}
}

func TestFilmFullOfFonts(t *testing.T) {
	if !canExtract {
		t.Skip("needs ffmpeg")
	}
	d := t.TempDir()
	os.WriteFile(d+"/s.srt", []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0o600)
	os.WriteFile(d+"/f.ttf", nil, 0o600)
	os.Truncate(d+"/f.ttf", 60<<20)
	args := []string{"-v", "error", "-i", d + "/s.srt", "-c:s", "copy"}
	for n := range 10 {
		args = append(args, "-attach", d+"/f.ttf", fmt.Sprintf("-metadata:s:t:%d", n), "mimetype=font/ttf")
	}
	if out, err := exec.Command("ffmpeg", append(args, d+"/v.mkv")...).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // as slow as a good connection
		f, _ := os.Open(d + "/v.mkv")
		defer f.Close()
		for {
			if _, err := io.CopyN(w, f, 10<<20); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer s.Close()
	h, on := newHub(), &EmbyFamily{Connection{ID: "c", Type: "jellyfin", URL: s.URL, Trusted: true}}
	j, err := h.subtitleJob(&Play{on: on, Subs: &Subtitles{URL: s.URL, Stream: 0}})
	if err != nil {
		t.Fatal(err)
	}
	for done := false; !done; time.Sleep(20 * time.Millisecond) {
		j.mu.Lock()
		done = j.done
		j.mu.Unlock()
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(j.dir); j.err == nil || err == nil {
		t.Error("it unpacked them all: ", j.err, err)
	}
}

func TestSubtitlesAtOnce(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	h, on := newHub(), &EmbyFamily{Connection{ID: "c", Type: "jellyfin", URL: s.URL, Trusted: true}}
	read := func(n int) (*subJob, error) {
		return h.subtitleJob(&Play{on: on, Subs: &Subtitles{URL: fmt.Sprint(s.URL, "/", n), Stream: -1}})
	}
	var all []*subJob
	for n := range maxReading {
		j, err := read(n)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, j)
	}
	if _, err := read(100); err == nil {
		t.Error("one server had more read than fits")
	}
	all[3].leave()
	if _, err := read(100); err != nil || len(h.subs) != maxReading {
		t.Error("one that nobody reads must make place", err, len(h.subs))
	}
}

func TestThin(t *testing.T) {
	h := newHub()
	first := h.NewRoom(roomTitle{}, "ann").(object)["room"].(string)
	other := h.NewRoom(roomTitle{}, "bob").(object)["room"].(string)
	for range mostRooms {
		h.NewRoom(roomTitle{}, "ann")
	}
	if h.rooms[first] != nil || h.rooms[other] == nil || len(h.rooms) != mostRooms+1 {
		t.Error("the oldest of the same account goes, and nobody else's", len(h.rooms))
	}
}

func TestOpenly(t *testing.T) {
	for typed, fine := range map[string]bool{"192.168.1.20:8096": true, "100.100.1.2": true, "nas:8096": true, "nas.local": true, "[fd00::1]:8096": true,
		"media.example.com": false, "8.8.8.8:8096": false, "http://media.example.com": true, "https://media.example.com": true} {
		tries, err := addresses(typed)
		if err != nil {
			t.Fatal(typed, err)
		}
		if err := openly(tries, len(tries)-1); (err == nil) != fine {
			t.Error(typed, err)
		}
	}
	if tries, _ := addresses("media.example.com"); openly(tries, 0) != nil {
		t.Error("https is always fine")
	}
}
