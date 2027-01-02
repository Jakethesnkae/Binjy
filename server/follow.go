package main

// New episodes of the shows someone follows come to this device by themselves, and go again once they're watched.
// The page asks for it now and then, because it knows whether this is mobile data.

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type follow struct {
	User   string   `json:"user"`
	Server string   `json:"server"`
	Show   string   `json:"show"`
	Title  string   `json:"title"`
	Kbps   int      `json:"kbps"`
	Known  []string `json:"known"` // the episodes that were there before, or that came already
}

const mostFollows = 200

func (s *shelf) readFollows() {
	raw, err := os.ReadFile(filepath.Join(s.folder, "follows.json"))
	if err == nil {
		json.Unmarshal(raw, &s.follows)
	}
}

func (s *shelf) keepFollows() error { // call with mu held
	raw, err := json.Marshal(s.follows)
	if err == nil {
		err = os.MkdirAll(s.folder, 0o700)
	}
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(s.folder, "follows.json"), raw)
}

func (a *App) followShow(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Server, ID string
		Kbps       int
		On         bool
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.shelf
	same := func(f *follow) bool { return f.User == u.ID && f.Server == d.Server && f.Show == d.ID }
	if !d.On {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.follows = slices.DeleteFunc(s.follows, same)
		return object{}, s.keepFollows()
	}
	on, err := u.all.find(d.Server, d.ID)
	if err != nil || d.ID == "" || d.Kbps != 0 && (d.Kbps < 500 || d.Kbps > 40000 || on.Conn().Type == "plex") {
		return nil, errBadID
	}
	if may, err := on.MayDownload(r.Context()); err != nil {
		return nil, err
	} else if !may {
		return nil, errRefused
	}
	show, err := on.Item(r.Context(), d.ID)
	if err != nil {
		return nil, err
	}
	if show.Kind != "show" {
		return nil, errBadID
	}
	f := &follow{User: u.ID, Server: d.Server, Show: d.ID, Title: show.Title, Kbps: d.Kbps}
	for _, e := range show.Episodes {
		f.Known = append(f.Known, e.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.follows = slices.DeleteFunc(s.follows, same)
	if len(s.follows) >= mostFollows {
		return nil, userError("That's as many shows as it can follow")
	}
	s.follows = append(s.follows, f)
	return object{}, s.keepFollows()
}

// checkFollows looks for new episodes of what this person follows. A server that doesn't answer is asked again the next time.
func (a *App) checkFollows(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Watched bool } // the others that were watched here go too
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.shelf
	s.mu.Lock()
	if d.Watched {
		for _, d := range slices.Clone(s.all) {
			if d.User == u.ID && d.At != nil && d.At.At > d.At.Length*.9 && s.old(d) {
				s.drop(d)
			}
		}
	}
	mine := slices.DeleteFunc(slices.Clone(s.follows), func(f *follow) bool { return f.User != u.ID })
	s.mu.Unlock()
	added := 0
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	// A few at a time, so a long list is quick and doesn't flood a small server.
	shows, busy := make([]*Item, len(mine)), make(chan struct{}, 6)
	var wait sync.WaitGroup
	for n, f := range mine {
		if on, err := u.all.find(f.Server, f.Show); err == nil {
			wait.Go(func() {
				busy <- struct{}{}
				defer func() { <-busy }()
				if show, err := on.Item(asShow(ctx), f.Show); err == nil {
					shows[n] = show
				}
			})
		}
	}
	wait.Wait()
	for n, f := range mine {
		show := shows[n]
		on, err := u.all.find(f.Server, f.Show)
		if show == nil || err != nil {
			continue
		}
		for _, e := range show.Episodes {
			if e.Seen {
				s.mu.Lock()
				for _, d := range slices.Clone(s.all) {
					if d.Auto && d.User == u.ID && d.Server == f.Server && d.Item.ID == e.ID && s.old(d) {
						s.drop(d)
					}
				}
				s.mu.Unlock()
			}
			if slices.Contains(f.Known, e.ID) {
				continue
			}
			if !e.Seen {
				if _, err := a.addDownload(ctx, u, on, e.ID, f.Kbps, "", "", true); err != nil {
					log.Printf("a new episode didn't come: %s", explain(err))
					break
				}
				added++
			}
			s.mu.Lock()
			f.Known = append(f.Known, e.ID)
			s.keepFollows()
			s.mu.Unlock()
		}
	}
	return object{"added": added}, nil
}

// old says whether a watched one can go: a day later, in case they stopped just before the end and want to see it.
func (s *shelf) old(d *download) bool {
	about, err := os.Stat(s.path(d, "about.json"))
	return err == nil && d.State == "done" && !d.Unsent && d.Key != s.now && time.Since(about.ModTime()) > 24*time.Hour
}
