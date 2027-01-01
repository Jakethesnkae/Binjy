package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestThere(t *testing.T) {
	for _, x := range []struct {
		episode  int
		here, to string
		want     int
	}{
		{3, "1-16", "1-16", 3}, {17, "17-28", "1-12", 1}, {28, "17-28", "1-12", 12}, {29, "17-28", "1-12", 0}, {16, "17-28", "1-12", 0},
		{5, "1-194", "892-1085", 896}, {29, "29", "1", 1}, {400, "1-", "1-", 400}, {1, "1", "1-2|-2", 2}, {1, "1-2", "1|2", 0}, {2, "1-2", "1|2", 1},
		{2, "1-", "1-|2", 0}, {1, "", "1", 0}, {1, "x-2", "1", 0}, {1, "1-2", "-4", 0}, {9, "1-", "1-4", 4},
	} {
		if got := there(x.episode, x.here, x.to); got != x.want {
			t.Errorf("%d of %q in %q: %d, not %d", x.episode, x.here, x.to, got, x.want)
		}
	}
}

func TestAniList(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("DATA_DIR", folder)
	type entry struct {
		id, progress int
		status       string
	}
	entries, heard, fetched, down := map[int]*entry{}, []string{}, 0, false
	length := map[int]int{1: 25, 4: 16, 5: 12, 9: 1}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list" {
			fetched++
			if down {
				w.WriteHeader(500)
				return
			}
			io.WriteString(w, `{"$meta":{"a":[1]},"anidb:5":{"anilist:3":{"1":"1"}},"tvdb_show:77:s1":{"anilist:1":{"1-25":"1-25"},"mal:8":{"1":"1"}},
				"tvdb_show:77:s4":{"anilist:4":{"1-16":"1-16"},"anilist:5":{"17-28":"1-12"}},"tmdb_show:88:s1":{"anilist:1":{"1-25":"1-25"}},"tmdb_movie:99":{"anilist:9":{"1":"1"}}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer a-long-enough-sign-in" {
			w.WriteHeader(400)
			io.WriteString(w, `{"errors":[{"status":400}]}`)
			return
		}
		var d struct {
			Query     string
			Variables map[string]any
		}
		json.NewDecoder(r.Body).Decode(&d)
		if strings.Contains(d.Query, "Viewer") {
			io.WriteString(w, `{"data":{"Viewer":{"name":"jay"}}}`)
			return
		}
		id := int(d.Variables["id"].(float64))
		switch {
		case strings.HasPrefix(d.Query, "query"):
			list := "null"
			if e := entries[id]; e != nil {
				list = fmt.Sprintf(`{"id":%d,"status":%q,"progress":%d}`, e.id, e.status, e.progress)
			}
			fmt.Fprintf(w, `{"data":{"Media":{"episodes":%d,"mediaListEntry":%s}}}`, length[id], list)
		default:
			what := "save"
			if strings.Contains(d.Query, "Delete") {
				what = "delete"
			} else {
				e := entries[id]
				if e == nil {
					e = &entry{id: id + 1000}
					entries[id] = e
				}
				if s, ok := d.Variables["status"].(string); ok {
					e.status = s
				}
				if p, ok := d.Variables["progress"].(float64); ok {
					e.progress = int(p)
				}
			}
			heard = append(heard, fmt.Sprint(what, " ", id, " ", d.Variables["status"], " ", d.Variables["progress"], " ", d.Variables["score"]))
			io.WriteString(w, `{"data":{}}`)
		}
	}))
	defer site.Close()
	api, at, wait, waits := anilistAPI, animeAt, animeWait, trackerWaits
	anilistAPI, animeAt, animeWait, trackerWaits = site.URL, site.URL+"/list", 0, []time.Duration{0}
	defer func() { anilistAPI, animeAt, animeWait, trackerWaits = api, at, wait, waits }()

	a := &App{}
	c := &Connection{Type: "anilist", URL: site.URL, Token: (&trackerKey{Access: "a-long-enough-sign-in"}).seal()}
	tell := func(what string, stars float64, title seenTitle, want ...string) {
		t.Helper()
		heard = nil
		if err := a.tellAniList(t.Context(), c, what, stars, []seenTitle{title}); err != nil {
			t.Error(what, err)
		}
		if !slices.Equal(heard, want) {
			t.Errorf("%s: %q, not %q", what, heard, want)
		}
	}
	show := func(eps ...episode) seenTitle { return seenTitle{"show", []string{"tmdb:88", "tvdb:77"}, eps} }
	film := seenTitle{"movie", []string{"tmdb:99"}, nil}
	tell("watched", 0, show(episode{4, 17}), "save 5 CURRENT 1 <nil>") // the second half of a season is another one there
	tell("watched", 0, show(episode{4, 17}))                           // again changes nothing
	tell("watched", 0, show(episode{4, 28}), "save 5 COMPLETED 12 <nil>")
	tell("watched", 0, show(episode{1, 24}, episode{1, 3}), "save 1 CURRENT 24 <nil>")
	tell("unwatched", 0, show(episode{1, 3})) // one in the middle
	tell("unwatched", 0, show(episode{1, 24}), "save 1 CURRENT 23 <nil>")
	tell("watched", 0, show(episode{9, 1})) // not on the list
	tell("rate", 4, show())                 // three seasons, each with stars of its own
	tell("rate", 4.5, film, "save 9 <nil> <nil> 90")
	tell("watched", 0, film, "save 9 COMPLETED 1 <nil>")
	tell("unsave", 0, film) // seen, so it stays
	delete(entries, 9)
	tell("save", 0, film, "save 9 PLANNING <nil> <nil>")
	tell("unsave", 0, film, "delete 1009 <nil> <nil> <nil>")
	tell("save", 0, seenTitle{"movie", []string{"tmdb:1"}, nil}) // not anime
	if fetched != 1 {
		t.Error("the list was fetched", fetched, "times")
	}
	a = &App{} // after a new start it's on the disk
	tell("watched", 0, show(episode{4, 2}), "save 4 CURRENT 2 <nil>")
	old := time.Now().Add(-30 * 24 * time.Hour)
	os.Chtimes(folder+"/anime.json.gz", old, old)
	a, down = &App{}, true // an old one is better than none
	tell("watched", 0, show(episode{4, 3}), "save 4 CURRENT 3 <nil>")
	if fetched != 2 {
		t.Error("the list was fetched", fetched, "times")
	}
	os.WriteFile(folder+"/anime.json.gz", []byte("half"), 0o600)
	a, down = &App{}, false
	tell("watched", 0, show(episode{4, 4}), "save 4 CURRENT 4 <nil>")
}

func TestJoin(t *testing.T) {
	var j joins
	got, err := j.start("https://app.example")
	if err != nil || got.WithCode != "https://app.example/join/"+got.Code || len(got.Code) != 9 {
		t.Fatal(got, err)
	}
	if k, err := j.take(got.Secret); err != nil || k.Access != "" {
		t.Error("before anyone allowed it:", k, err)
	}
	if j.give("AAAA-AAAA", trackerKey{Access: "x"}) || !j.give(got.Code, trackerKey{Access: "x"}) || j.give(got.Code, trackerKey{Access: "someone else's"}) {
		t.Error("a code takes one sign-in, and only its own")
	}
	if _, err := j.take(got.Code); err == nil {
		t.Error("the code that everyone can see must not give the sign-in")
	}
	if k, _ := j.take(got.Secret); k.Access != "x" {
		t.Error("it wasn't handed over")
	}
	if _, err := j.take(got.Secret); err == nil {
		t.Error("it's given once")
	}
	late, _ := j.start("https://app.example")
	j.by[late.Code].made = time.Now().Add(-joinLasts - time.Second)
	if j.give(late.Code, trackerKey{Access: "x"}) {
		t.Error("that code is too old")
	}
	j.start("https://app.example")
	if len(j.by) != 1 {
		t.Error("old ones stay:", len(j.by))
	}
	for range mostJoins {
		_, err = j.start("https://app.example")
	}
	if err == nil {
		t.Error("there is no end to them")
	}
}
