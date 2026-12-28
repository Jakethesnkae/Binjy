package main

// Small updates for the apps: newer pages than the ones inside. They are fetched quietly and used from the next start on.
// If new pages don't open twice in a row, the ones before them come back.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// level goes up when the pages start to need something new from this program. Older apps then keep the pages they have.
const level = 1

// made says when pages were made, in seconds since 1970, and the level they need. It is written when they are published.
type made struct {
	At    int64 `json:"at"`
	Needs int   `json:"needs"`
}

type newPages struct {
	mu     sync.Mutex
	folder string
	from   string
	inside int64 // when the pages in this program were made
	using  int64
	kept   struct {
		ETag  string `json:"etag"`
		Tries int    `json:"tries"` // starts with the newest pages that didn't get as far as showing them
		Good  int64  `json:"good"`  // the newest that did
		Bad   int64  `json:"bad"`   // the newest that never will
	}
}

func madeOf(pages fs.FS) made {
	var m made
	raw, _ := fs.ReadFile(pages, "made.json") // without it, such as while developing, everything else is newer
	_ = json.Unmarshal(raw, &m)
	return m
}

func (s *newPages) path(name string) string { return filepath.Join(s.folder, name) }

func (s *newPages) save() { // call with mu held
	raw, _ := json.Marshal(s.kept)
	if err := replaceFile(s.path("pages.json"), raw); err != nil {
		log.Print("couldn't keep what is known about updates: ", err)
	}
}

func openPages(data []byte) (fs.FS, made, error) {
	pages, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, made{}, err
	}
	m := madeOf(pages)
	if _, err := fs.Stat(pages, "index.html"); err != nil || m.At == 0 || m.Needs > level {
		return nil, m, errors.New("these pages aren't for this app")
	}
	return pages, m, nil
}

// pick gives the newest pages that work.
func (s *newPages) pick(inside fs.FS) fs.FS {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inside = madeOf(inside).At
	if raw, err := os.ReadFile(s.path("pages.json")); err == nil {
		_ = json.Unmarshal(raw, &s.kept)
	}
	data, err := os.ReadFile(s.path("pages.zip"))
	if err != nil {
		return inside
	}
	pages, m, err := openPages(data)
	if err != nil || m.At <= s.inside || m.At == s.kept.Bad {
		return inside
	}
	if m.At != s.kept.Good {
		if s.kept.Tries++; s.kept.Tries > 2 {
			log.Print("the newest pages didn't open, so the ones in the app are used")
			s.kept.Bad, s.kept.Tries = m.At, 0
			s.save()
			return inside
		}
		s.save()
	}
	s.using = m.At
	return pages
}

// opened is what the pages say once they are on the screen.
func (s *newPages) opened() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.using != 0 && s.kept.Good != s.using {
		s.kept.Good, s.kept.Tries = s.using, 0
		s.save()
	}
}

// look fetches newer pages if there are any. They come from GitHub over https, just like new versions of the app.
func (s *newPages) look(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s.mu.Lock()
	tag := s.kept.ETag
	s.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, "GET", s.from, nil)
	if err != nil {
		return err
	}
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return nil
	}
	if res.StatusCode != 200 {
		return statusError(res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 30<<20))
	if err != nil {
		return err
	}
	_, m, err := openPages(data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && m.At > max(s.using, s.inside) && m.At != s.kept.Bad {
		if err := replaceFile(s.path("pages.zip"), data); err != nil {
			return err
		}
		s.kept.Tries = 0
		log.Print("newer pages are ready for the next start")
	}
	s.kept.ETag = res.Header.Get("ETag")
	s.save()
	return err
}

// keepLooking is quiet when it doesn't work: without internet the app just goes on.
func (s *newPages) keepLooking(ctx context.Context) {
	for wait := 5 * time.Second; ; wait = 6 * time.Hour {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			if err := s.look(ctx); err != nil {
				log.Print("no newer pages: ", explain(err))
			}
		}
	}
}
