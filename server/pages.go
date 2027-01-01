package main

// Small updates for the apps: newer pages than the ones inside. They are fetched quietly and used from the next start on,
// or sooner if the person wants. If new pages don't open twice in a row, the ones in the app come back.
// GitHub makes them, and the owner signs them with deploy/mizly-release. app.mizly.org keeps a copy, which apps ask for first, and can't change anything in it.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// level goes up when the pages start to need something new from this program. Older apps then keep the pages they have.
const level = 3

const (
	cloudPages  = "https://app.mizly.org/apps/pages-2.bin" // the ones without a 2 are for apps that only know the key from before 2027
	githubPages = "https://github.com/Mizlytv/Mizly/releases/download/apps/pages-2.bin"
	// updateKey checks who signed. The other half is only on the owner's server. deploy/mizly-update knows this half too.
	updateKey = "MCowBQYDK2VwAyEAKe2lJmuH+eFX5JRNinZaqQuQWJu24T7qIzuYJ82SxYg="
)

// made says when pages were made, in seconds since 1970, and the level they need. It is written when they are published.
type made struct {
	At    int64 `json:"at"`
	Needs int   `json:"needs"`
}

type newPages struct {
	mu     sync.Mutex
	folder string
	from   []string // asked in this order
	signer ed25519.PublicKey
	copies bool  // this only hands them on, so it takes ones for newer apps too
	inside int64 // when the pages in this program were made
	using  int64
	site   atomic.Pointer[http.Handler]
	kept   struct {
		Tags  map[string]string `json:"tags"`  // what each place had last time
		Have  int64             `json:"have"`  // the newest that were fetched
		Tries int               `json:"tries"` // times the newest were started without getting as far as showing them
		Good  int64             `json:"good"`  // the newest that did
		Bad   int64             `json:"bad"`   // the newest that never will
		Level int               `json:"level"` // of the program that looked
	}
}

func signerOf(key string) ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 12+ed25519.PublicKeySize { // 12 bytes say which kind of key it is
		panic("the key for updates is broken")
	}
	return raw[12:]
}

func newPagesIn(folder string, from ...string) *newPages {
	s := &newPages{folder: folder, from: from, signer: signerOf(updateKey)}
	if raw, err := os.ReadFile(s.path("pages.json")); err == nil {
		_ = json.Unmarshal(raw, &s.kept)
	}
	if s.kept.Tags == nil || s.kept.Level != level { // a newer program may take the pages that the one before couldn't use
		s.kept.Tags, s.kept.Level = map[string]string{}, level
	}
	if _, err := os.Stat(s.path("pages.bin")); err != nil { // so it's fetched again
		s.kept.Have, s.kept.Tags = 0, map[string]string{}
	}
	return s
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

// open checks who signed the pages before it looks at anything in them. The signature comes first, then a zip file.
func (s *newPages) open(data []byte) (fs.FS, made, error) {
	if len(data) < ed25519.SignatureSize || !ed25519.Verify(s.signer, data[ed25519.SignatureSize:], data[:ed25519.SignatureSize]) {
		return nil, made{}, errors.New("these pages aren't signed by Mizly")
	}
	data = data[ed25519.SignatureSize:]
	pages, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, made{}, err
	}
	m := madeOf(pages)
	if _, err := fs.Stat(pages, "index.html"); err != nil || m.At == 0 || m.Needs > level && !s.copies {
		return nil, m, errors.New("these pages aren't for this app")
	}
	return pages, m, nil
}

// pick gives the newest pages that work.
func (s *newPages) pick(inside fs.FS) fs.FS {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inside, s.using = madeOf(inside).At, 0
	if s.kept.Have <= s.inside || s.kept.Have == s.kept.Bad {
		return inside
	}
	data, err := os.ReadFile(s.path("pages.bin"))
	if err != nil {
		return inside
	}
	pages, m, err := s.open(data)
	if err != nil || m.At != s.kept.Have { // broken on the disk, so it's fetched again
		s.kept.Have, s.kept.Tags = 0, map[string]string{}
		s.save()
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

// serve shows the newest pages that work, and newer ones once the person asks for them.
func (s *newPages) serve(mux *http.ServeMux, a *App, inside fs.FS) {
	renew := func() {
		site := website(s.pick(inside))
		s.site.Store(&site)
	}
	renew()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { (*s.site.Load()).ServeHTTP(w, r) })
	mux.Handle("POST /api/opened", handler(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if !a.local.knows(strings.Join(r.Header["Cookie"], "; ")) { // not a.member: also while the app asks who is watching
			return nil, errSignIn
		}
		return object{"newer": s.opened()}, nil
	}))
	mux.Handle("POST /api/renew", a.member(func(http.ResponseWriter, *http.Request, *User) (any, error) {
		renew()
		return object{}, nil
	}))
}

// hand gives the kept copy to apps.
func (s *newPages) hand(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	have := s.kept.Have
	file, err := os.Open(s.path("pages.bin"))
	s.mu.Unlock()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, have))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, file)
}

// opened is what the pages say once they are on the screen. It tells them whether there are newer ones.
func (s *newPages) opened() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.using != 0 && s.kept.Good != s.using {
		s.kept.Good, s.kept.Tries = s.using, 0
		s.save()
	}
	return s.kept.Have > max(s.using, s.inside) && s.kept.Have != s.kept.Bad
}

// look fetches newer pages from the first place that has them. A place that is down, behind or broken into doesn't matter as long as another one works.
func (s *newPages) look(ctx context.Context) error {
	var all []error
	for _, from := range s.from {
		newer, err := s.ask(ctx, from)
		if newer {
			return nil
		}
		all = append(all, err)
	}
	if slices.Contains(all, nil) {
		return nil
	}
	return errors.Join(all...)
}

func (s *newPages) ask(ctx context.Context, from string) (newer bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s.mu.Lock()
	tag := s.kept.Tags[from]
	s.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, "GET", from, nil)
	if err != nil {
		return false, err
	}
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return false, nil
	}
	if res.StatusCode != 200 {
		return false, statusError(res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 30<<20))
	if err != nil {
		return false, err
	}
	_, m, err := s.open(data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if newer = err == nil && m.At > max(s.kept.Have, s.inside); newer { // never back to an older one, signed or not
		if err := replaceFile(s.path("pages.bin"), data); err != nil {
			return false, err
		}
		s.kept.Have, s.kept.Tries = m.At, 0
		log.Print("newer pages are here")
	}
	s.kept.Tags[from] = res.Header.Get("ETag")
	s.save()
	return newer, err
}

// keepLooking is quiet when it doesn't work: without internet the app just goes on.
func (s *newPages) keepLooking(ctx context.Context, every time.Duration) {
	for wait := 5 * time.Second; ; wait = every {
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
