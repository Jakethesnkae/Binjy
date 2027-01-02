package main

// Films and episodes kept on this device, inside the apps. They play without internet, and also instead of the server's while there is one.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type download struct {
	Key        string `json:"key"`
	User       string `json:"user"` // the profile it belongs to
	Server     string `json:"server"`
	ServerName string `json:"serverName"`
	Item       *Item  `json:"item"`
	Rated      string `json:"rated"` // for an episode without a rating it's the show's
	Kbps       int    `json:"kbps"`  // 0 for the original
	Audio      string `json:"audio"` // what a smaller version was made with
	Sub        string `json:"sub"`
	State      string `json:"state"` // "waiting", "loading", "done" or "failed"
	Why        string `json:"why"`
	Have       int64  `json:"have"`
	Size       int64  `json:"size"`
	File       string `json:"file"`
	Version    string `json:"version,omitempty"` // which of several files of the title it is
	// Inside is where each track is within the file, counted from 1 for each kind. Beside are subtitles that are files of their own.
	Inside map[string]int        `json:"inside"`
	Beside map[string]besideFile `json:"beside"`
	At     *Place                `json:"at,omitempty"` // where they stopped, until the server knows it
	Unsent bool                  `json:"unsent"`
	Auto   bool                  `json:"auto,omitempty"` // it came by itself, and goes once it's watched
}

type besideFile struct {
	File   string `json:"file"`
	Styled bool   `json:"styled"`
}

type shelf struct {
	mu     sync.Mutex
	folder string
	all    []*download // the oldest first
	wake   chan struct{}
	stop   context.CancelFunc // ends the one that's loading
	now    string             // which that is
	held   bool               // nothing loads, because this is mobile data. The page knows that, and says it each time it opens
	// The shows whose new episodes come by themselves.
	follows []*follow
}

const mostDownloads = 1000

var errRefused = userError("Whoever runs this server doesn't let you download from it")

// openShelf reads what's there. Half a film from before goes on where it was.
func openShelf(folder string) *shelf {
	s := &shelf{folder: filepath.Join(folder, "downloads"), wake: make(chan struct{}, 1)}
	if runtime.GOOS == "js" { // a TV's page has no place for films
		return nil
	}
	s.readFollows()
	folders, _ := os.ReadDir(s.folder)
	for _, f := range folders {
		if !f.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.folder, f.Name(), "about.json"))
		d := &download{}
		if err != nil || json.Unmarshal(raw, d) != nil || d.Key != f.Name() || d.Item == nil {
			os.RemoveAll(filepath.Join(s.folder, f.Name()))
			continue
		}
		if d.State == "loading" {
			d.State = "waiting"
		}
		d.Item.rated = d.Rated
		s.all = append(s.all, d)
	}
	slices.SortFunc(s.all, func(a, b *download) int { return strings.Compare(a.Key, b.Key) })
	return s
}

func (s *shelf) path(d *download, name string) string { return filepath.Join(s.folder, d.Key, name) }

func (s *shelf) keep(d *download) error { // call with mu held
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return replaceFile(s.path(d, "about.json"), raw)
}

func exists(name string) bool { _, err := os.Stat(name); return err == nil }

func (s *shelf) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// find is this person's copy of a title that can play, or nil.
func (s *shelf) find(u *User, server, id string) *download {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.all {
		if d.User == u.ID && d.Server == server && d.Item.ID == id && d.State == "done" && d.fits(u) {
			return d
		}
	}
	return nil
}

func (d *download) fits(u *User) bool {
	return u.Kids == 0 || (&forKids{most: u.Kids}).may(d.Rated)
}

func (s *shelf) byKey(u *User, key string) *download { // call with mu held
	for _, d := range s.all {
		if d.Key == key && d.User == u.ID && d.fits(u) {
			return d
		}
	}
	return nil
}

func (s *shelf) drop(d *download) { // call with mu held
	if s.now == d.Key {
		s.stop()
	}
	s.all = slices.DeleteFunc(s.all, func(o *download) bool { return o == d })
	os.RemoveAll(filepath.Join(s.folder, d.Key))
}

// ---------- playing one

// onDevice stands in for the media server that a download came from.
type onDevice struct {
	Adapter // the server itself, or nil while there's no sign-in to it
	d       *download
	s       *shelf
	c       Connection
}

func (s *shelf) adapter(d *download, from Adapter) *onDevice {
	return &onDevice{from, d, s, Connection{ID: d.Server, Type: "device", Name: d.ServerName, URL: "http://device", Own: true, files: http.NewFileTransportFS(os.DirFS(s.folder))}}
}

func (o *onDevice) Conn() *Connection                 { return &o.c }
func (o *onDevice) Headers(string) http.Header        { return http.Header{} }
func (o *onDevice) Pass(string) url.Values            { return url.Values{} }
func (o *onDevice) Ping(context.Context, *Play) error { return nil }
func (o *onDevice) Stop(context.Context, *Play) error { return nil }
func (o *onDevice) Looks(context.Context, string) (*Looks, error) {
	return &Looks{}, nil // shortcut: none for a download; keep the pictures with it if people miss them
}

// plays says whether the file has these tracks. Otherwise the server is asked for them.
func (d *download) plays(audio, sub string) bool {
	if d.Kbps > 0 {
		return (audio == "" || audio == d.Audio) && sub == d.Sub
	}
	_, beside := d.Beside[sub]
	return (audio == "" || d.Inside[audio] > 0) && (sub == "" || beside || d.Inside[sub] > 0)
}

func (o *onDevice) Play(_ context.Context, w Want) (*Play, error) {
	d := o.d
	play := &Play{Entry: "/" + d.Key + "/" + d.File, How: "original"}
	if !w.can("everything") {
		return play, nil
	}
	play.Pick = &Pick{Audio: 1}
	if d.Kbps == 0 {
		for _, t := range d.Item.Audio {
			if t.ID == w.Audio || w.Audio == "" && t.Default {
				play.Pick.Audio = max(1, d.Inside[t.ID])
			}
		}
		play.Pick.Sub = d.Inside[w.Sub]
		if one, ok := d.Beside[w.Sub]; ok && exists(o.s.path(d, one.File)) {
			play.Subs = &Subtitles{URL: "http://device/" + d.Key + "/" + one.File, Stream: -1, Styled: one.Styled}
		}
	}
	return play, nil
}

func (o *onDevice) Remember(ctx context.Context, play *Play, at Place, state string) error {
	o.s.mu.Lock()
	o.d.At, o.d.Unsent = &at, true
	if state == "stop" || o.Adapter == nil {
		o.s.keep(o.d)
	}
	o.s.mu.Unlock()
	if state == "stop" {
		o.s.nudge() // the server hears it from there, now or once it's back
	}
	return nil
}

// tell passes on where someone stopped, once the server can be reached.
func (a *App) tellPlaces(ctx context.Context) {
	s := a.shelf
	s.mu.Lock()
	due := slices.DeleteFunc(slices.Clone(s.all), func(d *download) bool { return !d.Unsent || d.At == nil })
	s.mu.Unlock()
	silent := map[string]bool{}
	for _, d := range due {
		on := a.serverOf(d)
		if on == nil || silent[d.Server] {
			continue
		}
		s.mu.Lock()
		at := *d.At
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := on.Remember(ctx, &Play{on: on, item: d.Item.ID, Device: "mizly"}, at, "stop")
		cancel()
		silent[d.Server] = err != nil && !errors.As(err, new(statusError)) // the next one would only wait as long
		if err == nil && at.At >= at.Length*countsFrom {                   // seen without internet
			a.trackersOf(d.User).tell("watched", 0, watchedOn{on, d.Item.ID})
		}
		s.mu.Lock()
		if err == nil && *d.At == at {
			d.Unsent = false
			s.keep(d)
		}
		s.mu.Unlock()
	}
}

// stored is the title as it was when it was downloaded, with the place they have now.
func (s *shelf) stored(d *download) *Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := *d.Item
	i.Server, i.ServerName, i.Trailer = d.Server, d.ServerName, nil
	i.Subs = slices.Clone(i.Subs)
	for n, t := range i.Subs { // those inside the film would have to be taken out of it first
		_, i.Subs[n].Also = d.Beside[t.ID]
	}
	if d.At != nil && d.At.Length > 0 {
		if i.Resume = d.At.At; d.At.At > d.At.Length*.9 {
			i.Resume, i.Seen = 0, true
		}
		i.Percent = percent(i.Resume, d.At.Length)
	}
	return &i
}

// instead gives what's known here about a title whose server doesn't answer, or nil: a download, or a show with the episodes that are here.
func (s *shelf) instead(u *User, server, id string) *Item {
	if d := s.find(u, server, id); d != nil {
		return s.stored(d)
	}
	if s == nil {
		return nil
	}
	s.mu.Lock()
	all := slices.Clone(s.all)
	s.mu.Unlock()
	var show *Item
	for _, d := range all {
		if d.User != u.ID || d.Server != server || d.State != "done" || d.Item.Kind != "episode" || d.Item.Poster != id || !d.fits(u) {
			continue
		}
		i := s.stored(d)
		if show == nil {
			show = &Item{Card: newCard(id, "show", i.Title, "", ""), Rated: d.Rated, Episodes: []Episode{}, Audio: []Track{}, Subs: []Track{}, Chapters: []Chapter{}, Marks: []Mark{}}
			show.Server, show.ServerName = d.Server, d.ServerName
		}
		e := Episode{ID: i.ID, Title: i.Sub, Seen: i.Seen, Percent: i.Percent}
		var season, number int
		if n, _ := fmt.Sscanf(i.Code, "S%d E%d", &season, &number); n == 2 {
			e.Season, e.Episode = &season, &number
		}
		show.Episodes = append(show.Episodes, e)
	}
	if show != nil {
		slices.SortStableFunc(show.Episodes, func(a, b Episode) int {
			if a.Season == nil || b.Season == nil {
				return 0
			}
			return cmp.Or(*a.Season-*b.Season, *a.Episode-*b.Episode)
		})
	}
	return show
}

// ---------- getting them

// serverOf is the media server that a download comes from, as its own profile is signed in there.
func (a *App) serverOf(d *download) Adapter {
	if c := a.keptBy(d.User, func(c *kept) bool { return c.ID == d.Server && !c.strange }); c != nil {
		return adapterFor(*c)
	}
	return nil
}

func (a *App) keptBy(user string, is func(*kept) bool) *Connection {
	l := a.local
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.find(user)
	if p == nil {
		return nil
	}
	for _, c := range p.Connections {
		if is(c) {
			one := c.Connection
			one.Trusted, one.Own = true, true
			return &one
		}
	}
	return nil
}

// keepLoading gets one after the other, for as long as the app runs.
func (a *App) keepLoading(ctx context.Context) {
	type pause struct {
		long  time.Duration
		until time.Time
	}
	s, away := a.shelf, map[string]pause{} // servers that didn't answer, which the others don't wait for
	for {
		a.sweep()
		a.tellPlaces(ctx)
		s.mu.Lock()
		at, left, soon := -1, 0, time.Now().Add(5*time.Minute)
		for n, d := range s.all {
			if d.State != "waiting" {
				continue
			}
			left++
			if s.held {
				continue
			}
			if until := away[d.Server].until; until.After(time.Now()) {
				if until.Before(soon) {
					soon = until
				}
			} else if at < 0 {
				at = n
			}
		}
		if at < 0 {
			s.now = ""
			if s.held {
				left = 0 // Android needn't keep the app going for it
			}
			s.mu.Unlock()
			working(left)
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				clear(away)
			case <-time.After(time.Until(soon)):
			}
			continue
		}
		d := s.all[at]
		one, stop := context.WithCancel(ctx)
		s.now, s.stop = d.Key, stop
		d.State = "loading"
		s.mu.Unlock()
		working(left)
		had := d.Have
		err := a.load(one, d)
		stop()
		s.mu.Lock()
		gone := !slices.Contains(s.all, d)
		var says userError
		switch {
		case gone, ctx.Err() != nil:
		case err == nil:
			d.State, d.Why = "done", ""
		case errors.As(err, &says), errors.Is(err, statusError(404)):
			d.State, d.Why = "failed", explain(err)
			log.Printf("a download failed: %s", d.Why)
		default: // out of reach for now, so it goes on later
			d.State, d.Why = "waiting", explain(err)
		}
		if !gone {
			s.keep(d)
		}
		if d.Have > had || d.State != "waiting" {
			delete(away, d.Server)
		}
		if err != nil && !gone && d.State == "waiting" {
			long := min(max(away[d.Server].long*2, time.Second), time.Minute)
			away[d.Server] = pause{long, time.Now().Add(long)}
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
	}
}

// working tells the app around this how many there are to get, so Android lets it go on while another app is open.
var working = func() func(int) {
	last := 0
	return func(n int) {
		if n != last {
			last = n
			fmt.Printf("downloads %d\n", n)
		}
	}
}()

// sweep removes what belongs to a profile that's gone.
func (a *App) sweep() {
	s := a.shelf
	a.local.mu.Lock()
	var people []string
	for _, p := range append([]*person{&a.local.has.person}, a.local.has.Others...) {
		people = append(people, p.ID)
	}
	a.local.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range slices.Clone(s.all) {
		if !slices.Contains(people, d.User) {
			s.drop(d)
		}
	}
	if had := len(s.follows); had > 0 {
		if s.follows = slices.DeleteFunc(s.follows, func(f *follow) bool { return !slices.Contains(people, f.User) }); len(s.follows) < had {
			s.keepFollows()
		}
	}
}

// save gets one small thing beside the film. A missing one doesn't matter.
func (s *shelf) save(ctx context.Context, on Adapter, d *download, address, name string, most int64) error {
	if exists(s.path(d, name)) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	h := on.Headers("mizly")
	h.Set("Accept", "*/*")
	res, err := send(ctx, on.Conn().client(), "GET", address, h, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return statusError(res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err == nil && int64(len(raw)) > most {
		err = userError("Too big")
	}
	if err != nil {
		return err
	}
	return replaceFile(s.path(d, name), raw)
}

func (a *App) load(ctx context.Context, d *download) error {
	on := a.serverOf(d)
	if on == nil {
		return statusError(503) // not signed in there, or another server answers at its address
	}
	may, err := on.MayDownload(ctx)
	if err != nil {
		return err
	}
	if !may {
		return errRefused
	}
	s, c := a.shelf, on.Conn()
	for name, size := range map[string]string{"poster": "", "wide": "wide"} {
		if err := s.save(ctx, on, d, c.URL+on.Picture(d.Item.Poster, size), name, 5<<20); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	for id, one := range d.Beside {
		from := ""
		for _, t := range d.Item.Subs {
			if t.ID == id {
				from = t.From
			}
		}
		if err := s.save(ctx, on, d, c.URL+from, one.File, maxSubtitle); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if d.Kbps > 0 {
		return s.loadSmaller(ctx, on, d)
	}
	address, err := on.Original(aboutFile(ctx, d.Version), d.Item.ID)
	if err != nil {
		return err
	}
	return s.loadWhole(ctx, on, d, address)
}

var errNoSpace = userError("There isn't enough space on this device")

// write adds to the file, and counts.
func (s *shelf) write(d *download, f *os.File, from io.Reader) error {
	buf := make([]byte, 256<<10)
	for {
		n, err := from.Read(buf)
		if n > 0 {
			if _, bad := f.Write(buf[:n]); bad != nil {
				if errors.Is(bad, syscall.ENOSPC) || errors.Is(bad, syscall.Errno(112)) { // the second is how Windows says it
					return errNoSpace
				}
				return bad
			}
			s.mu.Lock()
			d.Have += int64(n)
			s.mu.Unlock()
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// loadWhole gets the file as it is, and goes on where it was when something came in between.
func (s *shelf) loadWhole(ctx context.Context, on Adapter, d *download, address string) error {
	f, err := os.OpenFile(s.path(d, d.File), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	have, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	h := on.Headers("mizly")
	h.Set("Accept", "*/*")
	if have > 0 {
		h.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	res, err := send(ctx, on.Conn().client(), "GET", address, h, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	size := int64(0)
	switch res.StatusCode {
	case 206:
		var from, to int64
		if fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &size); from != have || size <= have {
			return s.over(d, f, "the file changed")
		}
		if d.Size > 0 && size != d.Size {
			return s.over(d, f, "the file changed")
		}
	case 200:
		if size = res.ContentLength; have > 0 {
			if err := s.over(d, f, ""); err != nil {
				return err
			}
			have = 0
		}
	case 416:
		if d.Size > 0 && have == d.Size {
			return nil
		}
		return s.over(d, f, "the file changed")
	case 401, 403:
		return errRefused
	default:
		return statusError(res.StatusCode)
	}
	if kind := res.Header.Get("Content-Type"); strings.HasPrefix(kind, "text/") || strings.HasPrefix(kind, "application/json") { // a page that says something else
		return statusError(502)
	}
	if _, free, ok := disk(s.folder); ok && size > 0 && size-have > free {
		return errNoSpace
	}
	s.mu.Lock()
	d.Have, d.Size = have, max(0, size)
	s.keep(d)
	s.mu.Unlock()
	// A connection can go quiet without ending.
	quiet := time.AfterFunc(time.Minute, stop)
	defer quiet.Stop()
	if err := s.write(d, f, awake{res.Body, func() { quiet.Reset(time.Minute) }}); err != nil {
		return err
	}
	if size > 0 && d.Have != size {
		return io.ErrUnexpectedEOF
	}
	return f.Sync()
}

type awake struct {
	io.Reader
	heard func()
}

func (a awake) Read(p []byte) (int, error) { a.heard(); return a.Reader.Read(p) }

// over starts the file again from nothing.
func (s *shelf) over(d *download, f *os.File, why string) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	s.mu.Lock()
	d.Have, d.Size = 0, 0
	s.mu.Unlock()
	if why != "" {
		return errors.New(why)
	}
	return nil
}

// loadSmaller has the media server convert it, and puts the pieces it makes behind each other. That can't go on later, so it starts over when the app was closed.
func (s *shelf) loadSmaller(ctx context.Context, on Adapter, d *download) error {
	play, err := on.Play(ctx, Want{User: d.User, ID: d.Item.ID, File: d.Version, Audio: d.Audio, Sub: d.Sub, Kbps: d.Kbps, Device: "mizly-download~" + rand.Text() + ".web"})
	if err != nil {
		return err
	}
	if !play.HLS { // it was small enough already
		return s.loadWhole(ctx, on, d, on.Conn().URL+play.Entry)
	}
	defer func() { on.Stop(context.WithoutCancel(ctx), play) }()
	list, err := openPieces(ctx, on, play)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path(d, d.File), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	s.mu.Lock()
	d.Have = 0
	s.mu.Unlock()
	for {
		at, err := list.next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		for try := 0; ; try++ {
			from, start := int64(0), d.Have
			if from, err = f.Seek(0, io.SeekCurrent); err != nil {
				return err
			}
			var res *http.Response
			if res, err = list.get(ctx, at, 3*time.Minute); err == nil {
				err = s.write(d, f, res.Body)
				res.Body.Close()
			}
			if err == nil {
				break
			}
			if try == 3 || ctx.Err() != nil || errors.Is(err, errNoSpace) {
				return err
			}
			if bad := errors.Join(f.Truncate(from), seekTo(f, from)); bad != nil { // half a piece
				return bad
			}
			s.mu.Lock()
			d.Have = start
			s.mu.Unlock()
			time.Sleep(time.Second)
		}
		s.mu.Lock()
		d.Size = d.Have * int64(len(list.parts)) / int64(list.at) // what it will be about
		s.mu.Unlock()
	}
	if d.Have == 0 {
		return statusError(502)
	}
	s.mu.Lock()
	d.Size = d.Have
	s.mu.Unlock()
	return f.Sync()
}

func seekTo(f *os.File, at int64) error { _, err := f.Seek(at, io.SeekStart); return err }

// ---------- what each kind of server says to it

// MayDownload asks whether a server's owner allows this person to keep things.
func (p *Plex) MayDownload(ctx context.Context) (bool, error) {
	var root struct {
		MediaContainer struct{ AllowSync any } // true, 1 or "1", depending on the version
	}
	err := fetch(ctx, p.client(), "GET", p.URL+"/", p.Headers("mizly"), nil, &root)
	v := root.MediaContainer.AllowSync
	return v == nil || v == true || v == 1.0 || v == "1", err
}

func (p *Plex) Original(ctx context.Context, id string) (string, error) {
	m, err := p.metadata(ctx, id)
	if err != nil {
		return "", err
	}
	file, _ := ctx.Value(fileKey{}).(string)
	m.Media, _ = inFront(m.Media, func(n int, _ plexMedia) bool { return strconv.Itoa(n) == file })
	if len(m.Media) == 0 || len(m.Media[0].Part) == 0 {
		return "", userError("The server found nothing playable")
	}
	return p.URL + m.Media[0].Part[0].Key + "?download=1", nil
}

func (e *EmbyFamily) MayDownload(ctx context.Context) (bool, error) {
	var me struct {
		Policy struct{ EnableContentDownloading *bool }
	}
	err := e.get(ctx, "/Users/"+e.UserID, url.Values{}, &me)
	if errors.Is(err, statusError(404)) { // Silo doesn't say
		return true, nil
	}
	return me.Policy.EnableContentDownloading == nil || *me.Policy.EnableContentDownloading, err
}

func (e *EmbyFamily) Original(ctx context.Context, id string) (string, error) {
	if file, _ := ctx.Value(fileKey{}).(string); file != "" {
		if e.Type == "emby" {
			return e.URL + "/Items/" + id + "/Download?mediaSourceId=" + url.QueryEscape(file), nil
		}
		id = url.PathEscape(file) // there each file is also a title of its own
	}
	return e.URL + "/Items/" + id + "/Download", nil
}

// ---------- what the pages ask

var plainName = regexp.MustCompile(`^[a-z0-9]{1,5}$`)

// mayDownload tells before someone chooses a quality. "refused" says why not.
func (a *App) mayDownload(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	on, err := u.all.find(r.FormValue("server"))
	if err != nil {
		return nil, errBadID
	}
	if may, err := on.MayDownload(r.Context()); err != nil || may {
		return object{}, err
	}
	return object{"refused": errRefused.Error()}, nil
}

func (a *App) startDownload(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Server, ID, Audio, Sub, File string
		Kbps                         int
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	on, err := u.all.find(d.Server, d.ID, d.Audio, d.Sub, d.File)
	if err != nil || d.ID == "" {
		return nil, errBadID
	}
	if d.Kbps != 0 && (d.Kbps < 500 || d.Kbps > 40000) {
		return nil, errBadID
	}
	key, err := a.addDownload(aboutFile(r.Context(), d.File), u, on, d.ID, d.Kbps, d.Audio, d.Sub, false)
	if err != nil {
		return nil, err
	}
	return object{"key": key}, nil
}

func (a *App) addDownload(ctx context.Context, u *User, on Adapter, id string, kbps int, audio, sub string, auto bool) (string, error) {
	if kbps != 0 && on.Conn().Type == "plex" { // that's a paid feature of Plex's own
		return "", userError("From Plex only the original can be downloaded")
	}
	if may, err := on.MayDownload(ctx); err != nil {
		return "", err
	} else if !may {
		return "", errRefused
	}
	i, err := on.Item(ctx, id)
	if err != nil {
		return "", err
	}
	if i.File == nil {
		return "", userError("Choose a movie or an episode")
	}
	i.Server, i.ServerName = on.Conn().ID, on.Conn().Name
	version := i.Version
	i.Versions, i.Version = nil, "" // here there's only this one
	one := &download{Version: version, Key: fmt.Sprintf("%012x", time.Now().UnixMilli()) + strings.ToLower(rand.Text()[:8]), User: u.ID, Server: i.Server, ServerName: i.ServerName, Item: i, Rated: i.rated, Kbps: kbps, State: "waiting", Size: i.File.Size, Auto: auto,
		Inside: map[string]int{}, Beside: map[string]besideFile{}}
	if i.Kind == "episode" && one.Rated == "" {
		shows := map[string]string{i.Poster: ""}
		(&forKids{Adapter: on}).ratings(ctx, shows)
		one.Rated = shows[i.Poster]
	}
	kind, _, _ := strings.Cut(strings.ToLower(i.File.Container), ",")
	if !plainName.MatchString(kind) {
		kind = "mkv"
	}
	one.File = "film." + kind
	if kbps > 0 {
		one.Audio, one.Sub, one.File, one.Size = audio, sub, "film.ts", int64(i.Length)*int64(kbps)*125
		heard := slices.IndexFunc(i.Audio, func(t Track) bool { return t.ID == audio || audio == "" && t.Default })
		if heard >= 0 {
			i.Audio = i.Audio[heard : heard+1]
		} else if len(i.Audio) > 1 {
			i.Audio = i.Audio[:1]
		}
		i.Subs = slices.DeleteFunc(i.Subs, func(t Track) bool { return t.ID != sub }) // the one that's part of the picture
		i.File = &File{Container: "ts", Video: "h264", Kbps: kbps}
	} else {
		sounds, texts := 0, 0
		for _, t := range i.Audio {
			sounds++
			one.Inside[t.ID] = sounds
		}
		for _, t := range i.Subs {
			if t.From == "" {
				texts++
				one.Inside[t.ID] = texts
			} else if plainText(t.From, t.codec) {
				one.Beside[t.ID] = besideFile{fmt.Sprintf("text%d", len(one.Beside)+1), t.codec == "ass" || t.codec == "ssa"}
			}
		}
	}
	s := a.shelf
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.all) >= mostDownloads {
		return "", userError("That's as many downloads as fit")
	}
	for _, o := range s.all {
		if o.User == u.ID && o.Server == one.Server && o.Item.ID == i.ID {
			if o.State != "failed" {
				o.Auto = o.Auto && auto // asked for by hand, it stays
				return o.Key, nil
			}
			s.drop(o)
		}
	}
	if err := os.MkdirAll(filepath.Join(s.folder, one.Key), 0o700); err != nil {
		return "", err
	}
	if err := s.keep(one); err != nil {
		return "", err
	}
	s.all = append(s.all, one)
	s.nudge()
	return one.Key, nil
}

func plainText(from, codec string) bool {
	return strings.HasPrefix(from, "/") && slices.Contains([]string{"srt", "subrip", "vtt", "webvtt", "ass", "ssa"}, codec)
}

func (a *App) downloads(_ http.ResponseWriter, _ *http.Request, u *User) (any, error) {
	s := a.shelf
	s.mu.Lock()
	mine := slices.DeleteFunc(slices.Clone(s.all), func(d *download) bool { return d.User != u.ID || !d.fits(u) })
	s.mu.Unlock()
	out := []object{}
	for _, d := range mine {
		i := s.stored(d)
		s.mu.Lock()
		out = append(out, object{"key": d.Key, "item": i.Card, "length": i.Length, "state": d.State, "why": d.Why, "have": d.Have, "size": d.Size, "kbps": d.Kbps, "audio": d.Audio, "sub": d.Sub, "auto": d.Auto})
		s.mu.Unlock()
	}
	follows := []object{}
	s.mu.Lock()
	for _, f := range s.follows {
		if f.User == u.ID {
			follows = append(follows, object{"server": f.Server, "id": f.Show, "title": f.Title})
		}
	}
	s.mu.Unlock()
	answer := object{"items": out, "follows": follows}
	if _, free, ok := disk(s.folder); ok {
		answer["free"] = free
	}
	return answer, nil
}

func (a *App) dropDownload(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	a.shelf.mu.Lock()
	defer a.shelf.mu.Unlock()
	one := a.shelf.byKey(u, d.Key)
	if one == nil {
		return nil, errBadID
	}
	a.shelf.drop(one)
	return object{}, nil
}

// holdDownloads stops them all for now, or lets them go on.
func (a *App) holdDownloads(w http.ResponseWriter, r *http.Request, _ *User) (any, error) {
	var d struct{ Hold bool }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.shelf
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.Hold != s.held {
		if s.held = d.Hold; s.held && s.stop != nil {
			s.stop()
		}
		s.nudge()
	}
	return object{}, nil
}

func (a *App) retryDownload(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	a.shelf.mu.Lock()
	defer a.shelf.mu.Unlock()
	one := a.shelf.byKey(u, d.Key)
	if one == nil {
		return nil, errBadID
	}
	if one.State == "failed" {
		one.State, one.Why = "waiting", ""
	}
	a.shelf.nudge()
	return object{}, a.shelf.keep(one)
}

func (a *App) downloadPicture(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	a.shelf.mu.Lock()
	one := a.shelf.byKey(u, r.PathValue("key"))
	a.shelf.mu.Unlock()
	if one == nil {
		return nil, errGone
	}
	return nil, a.shelf.picture(w, one, r.URL.Query().Get("size"))
}

func (s *shelf) picture(w http.ResponseWriter, d *download, size string) error {
	name := "poster"
	if strings.TrimSuffix(size, "2") != "" {
		name = "wide"
	}
	raw, err := os.ReadFile(s.path(d, name))
	kind := http.DetectContentType(raw)
	if err != nil || size == "logo" || !strings.HasPrefix(kind, "image/") {
		return errGone
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Write(raw)
	return nil
}

func (a *App) downloadRoutes(mux *http.ServeMux) {
	if a.shelf == nil {
		return
	}
	mux.Handle("GET /api/downloads", a.member(a.downloads))
	mux.Handle("POST /api/downloads", a.member(a.startDownload))
	mux.Handle("GET /api/downloads/may", a.member(a.mayDownload))
	mux.Handle("POST /api/downloads/follow", a.member(a.followShow))
	mux.Handle("POST /api/downloads/check", a.member(a.checkFollows))
	mux.Handle("POST /api/downloads/drop", a.member(a.dropDownload))
	mux.Handle("POST /api/downloads/hold", a.member(a.holdDownloads))
	mux.Handle("POST /api/downloads/retry", a.member(a.retryDownload))
	mux.Handle("GET /api/downloads/{key}/picture", a.member(a.downloadPicture))
}

// ---------- subtitles without ffmpeg, which the apps don't bring

var (
	srtTime = regexp.MustCompile(`^\s*(?:(\d+):)?(\d{1,2}):(\d{1,2})[,.](\d{1,3})\s*-->\s*(?:(\d+):)?(\d{1,2}):(\d{1,2})[,.](\d{1,3})`)
	srtTag  = regexp.MustCompile(`</?([biu])>`)
	anyTag  = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
)

const plainStyle = "[Script Info]\nScriptType: v4.00+\nPlayResX: 384\nPlayResY: 288\nScaledBorderAndShadow: yes\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
	"Style: Default,Arial,16,&Hffffff,&Hffffff,&H0,&H0,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"

// toASS writes SubRip or WebVTT the way ffmpeg does.
func toASS(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff"))
	out := bytes.NewBufferString(plainStyle)
	lines := strings.Split(strings.ReplaceAll(strings.ToValidUTF8(string(raw), "?"), "\r\n", "\n"), "\n")
	stamp := func(m []string) string {
		return fmt.Sprintf("%s:%02s:%02s.%.2s", cmp.Or(strings.TrimLeft(m[0], "0"), "0"), m[1], m[2], (m[3] + "00")[:max(2, len(m[3]))])
	}
	for i := 0; i < len(lines); i++ {
		m := srtTime.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		var said []string
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
			said = append(said, lines[i])
		}
		text := srtTag.ReplaceAllStringFunc(strings.Join(said, `\N`), func(t string) string {
			if t[1] == '/' {
				return "\x01" + t[2:3] + "0\x02"
			}
			return "\x01" + t[1:2] + "1\x02"
		})
		text = anyTag.ReplaceAllString(text, "")
		text = strings.NewReplacer("{", "(", "}", ")", "&lt;", "<", "&gt;", ">", "&amp;", "&", "&nbsp;", " ").Replace(text)
		text = strings.NewReplacer("\x01", `{\`, "\x02", "}").Replace(text)
		fmt.Fprintf(out, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", stamp(m[1:5]), stamp(m[5:9]), text)
	}
	return out.Bytes()
}

func init() {
	mime.AddExtensionType(".ts", "video/mp2t")
	mime.AddExtensionType(".mkv", "video/x-matroska")
}
