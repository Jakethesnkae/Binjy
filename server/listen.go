package main

// Listen along: the film plays on a TV or a computer, and a phone plays only its sound, in a language of its own.
// The player here leads and says where it is. A phone scans a code, needs no app and no sign-in, and gets this one film's sound for as long as it plays.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	mostEars  = 8                // phones on one film
	quietEars = 30 * time.Second // after this long without a word from the player, it's over
	earsKbps  = 500              // the smallest picture a media server makes, because few can send a film's sound alone
)

type listening struct {
	key, user string
	on        Adapter
	item      *Item
	step      int // goes up with every other film
	at, rate  float64
	paused    bool
	when      float64 // on this device's clock, when the player was there
	heard     time.Time
	ears      map[string]*ear
}

// ear is one phone.
type ear struct {
	changed chan struct{}
	play    *Play
	hub     string // its key there
}

type listens struct {
	mu   sync.Mutex
	all  map[string]*listening // by key
	door net.Listener          // inside an app: where phones at home come in
}

var earClock = time.Now()

// earNow is this device's clock for phones, in milliseconds.
func earNow() float64 { return float64(time.Since(earClock).Microseconds()) / 1000 }

func (l *listening) tell() { // call with mu held
	for _, e := range l.ears {
		select {
		case e.changed <- struct{}{}:
		default:
		}
	}
}

// view is all a phone hears about the film: nothing about the media server it's on.
func (l *listening) view() object {
	tracks := []object{}
	for _, t := range l.item.Audio {
		tracks = append(tracks, object{"id": t.ID, "label": t.Label, "lang": t.Lang, "default": t.Default})
	}
	return object{"title": titleOf(l.item), "step": l.step, "at": l.at, "when": l.when, "now": earNow(), "paused": l.paused, "rate": l.rate, "tracks": tracks}
}

// listen hears from the player that leads: the first time it opens the film to phones, and then it says where it is.
func (a *App) listen(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Key, Server, ID string
		At, When, Rate  float64
		Paused, Over    bool
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.ears
	s.mu.Lock()
	l := s.all[d.Key]
	if l != nil && l.user != u.ID {
		l = nil
	}
	same := l != nil && l.item.ID == d.ID && l.on.Conn().ID == d.Server
	s.mu.Unlock()
	if d.Over {
		if l != nil {
			a.hush(l)
		}
		return object{}, nil
	}
	if d.Key != "" && l == nil {
		return object{"over": true}, nil
	}
	if !(d.At >= 0) || !(d.Rate >= .25 && d.Rate <= 8) {
		return nil, userError("Bad request")
	}
	var on Adapter
	var item *Item
	if !same {
		var err error
		if on, err = u.all.find(d.Server, d.ID); err != nil || d.ID == "" {
			return nil, errBadID
		}
		if item, err = on.Item(r.Context(), d.ID); err != nil {
			return nil, err
		}
	}
	if l == nil {
		if err := a.openEars(); err != nil {
			log.Print("no way in for phones: ", err)
			return nil, userError("Phones can't reach this device. Check that it's on your home network")
		}
		l = &listening{key: strings.ToLower(rand.Text()), user: u.ID, ears: map[string]*ear{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all[l.key] == nil {
		if d.Key != "" { // it ended while the film was looked up
			return object{"over": true}, nil
		}
		for _, old := range s.all { // one film for each person
			if old.user == u.ID {
				go a.hush(old)
			}
		}
		s.all[l.key] = l
		go a.keepEars(l)
	}
	if item != nil {
		l.on, l.item = on, item
		l.step++
	}
	now := earNow()
	if d.When <= 0 || d.When > now || d.When < now-5000 { // the first time the page doesn't know this clock yet
		d.When = now
	}
	l.at, l.when, l.rate, l.paused, l.heard = d.At, d.When, d.Rate, d.Paused, time.Now()
	l.tell()
	return object{"key": l.key, "url": a.earsURL(l.key), "people": len(l.ears), "now": now}, nil
}

// keepEars keeps the sound coming until the film is over, and ends it when the player is gone.
func (a *App) keepEars(l *listening) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for n := 1; ; n++ {
		<-tick.C
		s := a.ears
		s.mu.Lock()
		gone, over := s.all[l.key] != l, time.Since(l.heard) > quietEars
		plays := []*Play{}
		for _, e := range l.ears {
			if e.play != nil {
				plays = append(plays, e.play)
			}
		}
		s.mu.Unlock()
		if gone {
			return
		}
		if over {
			a.hush(l)
			return
		}
		if n%4 == 0 { // or the media server thinks nobody listens
			for _, p := range plays {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				p.on.Ping(ctx, p)
				cancel()
			}
		}
	}
}

// hush ends it for every phone. The last one closes the way in.
func (a *App) hush(l *listening) {
	s := a.ears
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all[l.key] != l {
		return
	}
	delete(s.all, l.key)
	l.tell()
	for _, e := range l.ears {
		a.quiet(e)
	}
	if len(s.all) == 0 && s.door != nil {
		s.door.Close()
		s.door = nil
	}
}

// quiet tells the media server that a phone stopped. Nothing is remembered as watched. Call with mu held.
func (a *App) quiet(e *ear) {
	p, key := e.play, e.hub
	if p == nil {
		return
	}
	e.play, e.hub = nil, ""
	a.hub.mu.Lock()
	delete(a.hub.plays, key)
	a.hub.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p.on.Stop(ctx, p)
	}()
}

// ---------- phones

func (a *App) earsOf(r *http.Request) *listening { // call with mu held
	return a.ears.all[r.PathValue("key")]
}

// hearWhere keeps telling a phone where the film is.
func (a *App) hearWhere(w http.ResponseWriter, r *http.Request) {
	s, id := a.ears, r.PathValue("ear")
	s.mu.Lock()
	l := a.earsOf(r)
	if l == nil || !validID.MatchString(id) || l.ears[id] == nil && len(l.ears) >= mostEars {
		full := l != nil
		s.mu.Unlock()
		if full {
			reply(w, 429, object{"error": "Too many phones are listening"})
		} else {
			reply(w, 404, object{"error": "This film is over"})
		}
		return
	}
	e := &ear{changed: make(chan struct{}, 1)}
	if old := l.ears[id]; old != nil { // it lost its connection, and goes on with the same sound
		e.play, e.hub, old.play = old.play, old.hub, nil
	}
	l.ears[id] = e
	s.mu.Unlock()
	defer func() {
		time.AfterFunc(15*time.Second, func() { // a phone that changes networks comes back
			s.mu.Lock()
			defer s.mu.Unlock()
			if l.ears[id] == e {
				delete(l.ears, id)
				a.quiet(e)
			}
		})
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		s.mu.Lock()
		var say object
		if s.all[l.key] == l && l.ears[id] == e {
			say = l.view()
		}
		s.mu.Unlock()
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if say == nil {
			lines.Encode(object{"over": true})
			return
		}
		if lines.Encode(say) != nil || out.Flush() != nil {
			return
		}
		select {
		case <-e.changed:
		case <-beat.C:
		case <-r.Context().Done():
			return
		}
	}
}

// hearSound starts the film's sound for a phone, with the track it chose.
func (a *App) hearSound(w http.ResponseWriter, r *http.Request) (any, error) {
	var d struct{ Audio string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s, id := a.ears, r.PathValue("ear")
	s.mu.Lock()
	l := a.earsOf(r)
	if l == nil || l.ears[id] == nil {
		s.mu.Unlock()
		return nil, errGone
	}
	on, film, step, user := l.on, l.item, l.step, l.user
	s.mu.Unlock()
	if !slices.ContainsFunc(film.Audio, func(t Track) bool { return t.ID == d.Audio }) {
		d.Audio = ""
	}
	answer, play, err := a.hub.StartPlay(r.Context(), on, Want{User: user, ID: film.ID, Audio: d.Audio, Kbps: earsKbps, Can: []string{"nothing"}, Device: "ears" + id, On: "web", About: url.Values{"name": {"Listen along"}}.Encode()})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := l.ears[id]
	now := &ear{play: play, hub: answer["play"].(string)}
	if s.all[l.key] != l || e == nil || l.step != step { // it ended, or went on to the next one
		a.quiet(now)
		return nil, errGone
	}
	a.quiet(e)
	e.play, e.hub = now.play, now.hub
	return object{"url": answer["url"], "hls": play.HLS, "step": step}, nil
}

// ---------- the way in

// openEars lets phones at home reach this device. On a server they already can. Call without mu.
func (a *App) openEars() error {
	if a.local == nil {
		return nil
	}
	s := a.ears
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.door != nil {
		return nil
	}
	if len(ownIPs()) == 0 {
		return fmt.Errorf("no address at home")
	}
	on, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return err
	}
	s.door = on
	go (&http.Server{Handler: http.HandlerFunc(a.earsDoor), ReadHeaderTimeout: 10 * time.Second}).Serve(on)
	return nil
}

// earsURL is what the code says. On a server it starts from the address that the page knows. Call with mu held.
func (a *App) earsURL(key string) string {
	if a.local == nil || a.ears.door == nil {
		return "/listen/" + key
	}
	all := ownIPs()
	ip := all[0]
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // the one that leads out of the house, and not to a virtual machine. Sends nothing
		if out := c.LocalAddr().(*net.UDPAddr).IP; slices.ContainsFunc(all, out.Equal) {
			ip = out
		}
		c.Close()
	}
	return fmt.Sprintf("http://%s:%d/listen/%s", ip, a.ears.door.Addr().(*net.TCPAddr).Port, key)
}

var earsFiles = []string{"/listen.js", "/style.css", "/lang.txt", "/icon.svg", "/font.woff2"}

// earsDoor lets phones have this page, its sound, and nothing else of Mizly.
func (a *App) earsDoor(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, path := net.ParseIP(host), r.URL.Path
	may := strings.HasPrefix(path, "/listen/") || r.Method == "GET" && (slices.Contains(earsFiles, path) || strings.HasPrefix(path, "/lib/hls-"))
	if key, ok := strings.CutPrefix(path, "/play/"); ok && r.Method == "GET" {
		key, _, _ = strings.Cut(key, "/")
		a.ears.mu.Lock()
		for _, l := range a.ears.all {
			for _, e := range l.ears {
				may = may || e.hub == key && key != ""
			}
		}
		a.ears.mu.Unlock()
	}
	if ip == nil || !onNetwork(ip) || !may || strings.Contains(path, "/../") {
		http.NotFound(w, r)
		return
	}
	r.Header.Del("Cookie")
	a.all.ServeHTTP(w, r)
}

func (a *App) earsRoutes(mux *http.ServeMux) {
	if runtime.GOOS == "js" { // a TV's page can't let anyone in
		return
	}
	a.ears = &listens{all: map[string]*listening{}}
	mux.Handle("POST /api/listen", a.member(a.listen))
	mux.HandleFunc("GET /listen/{key}", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/listen.html"
		mux.ServeHTTP(w, r)
	})
	mux.Handle("GET /listen/{key}/now", handler(func(http.ResponseWriter, *http.Request) (any, error) { return object{"now": earNow()}, nil }))
	mux.HandleFunc("GET /listen/{key}/{ear}/where", a.hearWhere)
	mux.Handle("POST /listen/{key}/{ear}/sound", handler(a.hearSound))
}
