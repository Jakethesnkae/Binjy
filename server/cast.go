package main

// Playing on a TV that isn't running Mizly: Chromecasts, and TVs that take films over DLNA. Only inside the apps, which are in the same home as the TV.
// The TV gets the film straight from the media server where it can. Mizly tells it what to do, and tells the media server where it is.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// tv is one that was heard on the network.
type tv struct {
	ID, Name, Kind, Model string // Kind is "chromecast" or "dlna"
	at                    string // a Chromecast's address and port
	transport, volume     string // where a DLNA TV takes orders
	takes                 string // the formats it says it plays
	seen                  time.Time
}

// tvState is what a TV says about the film.
type tvState struct {
	at, length      float64
	paused, loading bool
	over            bool // it came to its end
	failed          bool // it can't play this
	left            bool // something else plays there now, or someone stopped it
	volume          float64
}

type media struct {
	url, kind, title, picture string
	hls, fmp4                 bool
	start, length             float64
}

// remote steers one TV. Each kind has its own.
type remote interface {
	load(context.Context, media) error
	do(ctx context.Context, what string, to float64) error // "play", "pause", "seek", "volume" or "stop"
	state(context.Context) (tvState, error)
	close()
}

// casting is a film on a TV.
type casting struct {
	mu     sync.Mutex
	tv     tv
	user   string
	on     Adapter
	want   Want
	item   *Item
	play   *Play
	key    string // of its address on this device
	remote remote
	now    tvState
	said   time.Time
	from   float64 // where the file that the TV has begins, when it can't skip in it by itself
	piped  bool
	plain  bool   // what every TV takes, because it failed with better
	shown  object // what the page heard last, for while it's busy with the TV. Behind casts.mu
	stop   context.CancelFunc
	orders chan order
}

type order struct {
	Do    string
	At    *float64
	To    *float64
	Audio *string
	Sub   *string
	sub   bool // whether Sub was said, because null turns them off
}

type casts struct {
	mu      sync.Mutex
	tvs     map[string]tv
	looked  time.Time
	looking chan struct{} // closed when the search is over
	playing map[string]*casting
	door    net.Listener // where TVs get what they can't get from the media server
}

const tvAway = 10 * time.Minute

// look listens for TVs, unless it just did.
func (c *casts) look() chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.looking != nil || time.Since(c.looked) < 15*time.Second {
		if c.looking == nil {
			done := make(chan struct{})
			close(done)
			return done
		}
		return c.looking
	}
	done := make(chan struct{})
	c.looking = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		hearTVs(ctx, func(t tv) {
			c.mu.Lock()
			defer c.mu.Unlock()
			t.seen = time.Now()
			c.tvs[t.ID] = t
		})
		c.mu.Lock()
		c.looked, c.looking = time.Now(), nil
		c.mu.Unlock()
		close(done)
	}()
	return done
}

// ownIPs are this device's addresses at home. Android doesn't list them, but tells which one it would use.
func ownIPs() (out []net.IP) {
	all, _ := net.InterfaceAddrs()
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			out = append(out, n.IP.To4())
		}
	}
	if len(out) == 0 {
		if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // sends nothing
			defer c.Close()
			if ip := c.LocalAddr().(*net.UDPAddr).IP; ip.IsPrivate() {
				out = append(out, ip)
			}
		}
	}
	return out
}

// onNetwork tells whether an address is on this network, so nothing from outside gets a film or an order.
func onNetwork(ip net.IP) bool {
	all, _ := net.InterfaceAddrs()
	return ip.IsPrivate() || ip.IsLoopback() || slices.ContainsFunc(all, func(a net.Addr) bool { n, ok := a.(*net.IPNet); return ok && n.Contains(ip) })
}

// Where to ask. Tests ask somewhere else.
var castGroup, dlnaGroup = "224.0.0.251:5353", "239.255.255.250:1900"

// hearTVs asks everything at home, and waits for answers until ctx is over. It asks from a port of its own, so the answers come only to it.
func hearTVs(ctx context.Context, found func(tv)) {
	from := ownIPs()
	if len(from) == 0 {
		from = []net.IP{net.IPv4zero}
	}
	var wait sync.WaitGroup
	known := sync.Map{}
	for _, ip := range from {
		s, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
		if err != nil {
			continue
		}
		context.AfterFunc(ctx, func() { s.Close() })
		wait.Go(func() {
			for range 3 { // some answer slowly, and a question can get lost
				for group, ask := range map[string]string{castGroup: castQuestion, dlnaGroup: dlnaQuestion} {
					if to, err := net.ResolveUDPAddr("udp4", group); err == nil {
						s.WriteTo([]byte(ask), to)
					}
				}
				select {
				case <-ctx.Done():
				case <-time.After(700 * time.Millisecond):
				}
			}
		})
		wait.Go(func() {
			buf := make([]byte, 9000)
			for {
				n, who, err := s.ReadFromUDP(buf)
				if err != nil {
					return
				}
				if !onNetwork(who.IP) {
					continue
				}
				if strings.HasPrefix(string(buf[:n]), "HTTP/1.1 200") {
					where := dlnaPlace(string(buf[:n]), who.IP)
					if _, twice := known.LoadOrStore(where, true); where != "" && !twice {
						wait.Go(func() {
							if t, ok := dlnaTV(ctx, where); ok {
								found(t)
							}
						})
					}
				} else {
					for _, t := range castTVs(buf[:n], who.IP) {
						found(t)
					}
				}
			}
		})
	}
	wait.Wait()
}

// ---------- the film

// can is what to ask the media server for. What a TV says about itself isn't always true, so a film that fails is asked for again in the plainest way.
func (t tv) can(plain bool) []string {
	if plain {
		return []string{"nothing"}
	}
	if t.Kind == "dlna" {
		out := []string{"ac3", "eac3"}
		if strings.Contains(t.takes, "matroska") || strings.Contains(t.takes, "x-mkv") {
			out = append(out, "hevc", "hevc-10", "h264-10", "mkv:h264", "mkv:hevc")
		}
		return out
	}
	if oldCast.MatchString(t.Model) {
		return []string{"opus", "flac"}
	}
	return []string{"hevc", "hevc-10", "vp9", "ac3", "eac3", "opus", "flac"}
}

var fileKinds = map[string]string{"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/mp4", "mkv": "video/x-matroska", "webm": "video/webm", "ts": "video/mp2t", "m2ts": "video/mp2t", "avi": "video/x-msvideo"}

// begin asks the media server for the film as this TV takes it, and gives it to the TV. Call with c.mu held.
func (a *App) begin(ctx context.Context, c *casting, at float64) error {
	a.letGo(c)
	c.want.Can, c.want.Draw = c.tv.can(c.plain), false
	c.want.About = url.Values{"name": {short(c.tv.Name, 40)}}.Encode()
	want := c.want
	want.Kbps = c.kbps()
	_, play, err := a.hub.StartPlay(ctx, c.on, want)
	if err != nil {
		return err
	}
	play.mine = c.on.Conn().Own
	c.play, c.from, c.piped = play, 0, false
	kind := "mp4"
	if c.item.File != nil {
		kind, _, _ = strings.Cut(strings.ToLower(c.item.File.Container), ",")
	}
	m := media{url: c.on.Conn().URL + play.signed(), kind: cmp.Or(fileKinds[kind], "video/mp4"), hls: play.HLS, title: titleOf(c.item), start: at, length: c.item.Length,
		picture: c.on.Conn().URL + (&Play{on: c.on, Device: "mizly", Entry: c.on.Picture(c.item.Poster, "")}).signed()}
	if play.HLS {
		m.kind = "application/vnd.apple.mpegurl"
		m.fmp4 = strings.Contains(strings.ToLower(play.Entry), "segmentcontainer=mp4") || strings.Contains(play.Entry, "container%3Dmp4")
	}
	// A DLNA TV knows neither playlists nor, mostly, secure addresses. Nor does any TV find this device under its own name for itself.
	if secure := strings.HasPrefix(c.on.Conn().URL, "https:"); c.tv.Kind == "dlna" && (play.HLS || secure) {
		if c.piped = play.HLS; c.piped {
			m.kind, m.hls, c.from = "video/mp2t", false, at
			m.start = 0
		}
		if m.url, err = a.castDoor(c); err != nil {
			return err
		}
	}
	return c.remote.load(ctx, m)
}

func titleOf(i *Item) string {
	out := []string{}
	for _, s := range []string{i.Title, i.Code, i.Sub} {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "  ")
}

// letGo tells the media server that this play is over. Call with c.mu held.
func (a *App) letGo(c *casting) {
	if c.play == nil {
		return
	}
	play, at := c.play, Place{At: c.now.at, Length: cmp.Or(c.now.length, c.item.Length), Paused: true}
	c.play = nil
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		play.remember(ctx, at, true)
		play.on.Stop(ctx, play)
	}()
}

// castDoor opens a way to this device for TVs, and gives the address of this film there. Nobody can guess it.
func (a *App) castDoor(c *casting) (string, error) {
	s := a.casts
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.door == nil {
		on, err := net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			return "", err
		}
		s.door = on
		go (&http.Server{Handler: http.HandlerFunc(a.castFile), ReadHeaderTimeout: 10 * time.Second}).Serve(on)
	}
	to, err := url.Parse(c.tv.transport)
	if err != nil {
		return "", err
	}
	way, err := net.Dial("udp4", net.JoinHostPort(to.Hostname(), "9")) // which of this device's addresses the TV can reach
	if err != nil {
		return "", err
	}
	defer way.Close()
	name := "film"
	if c.piped {
		name = "film.ts"
	}
	return fmt.Sprintf("http://%s/%s/%s", net.JoinHostPort(way.LocalAddr().(*net.UDPAddr).IP.String(), fmt.Sprint(s.door.Addr().(*net.TCPAddr).Port)), c.key, name), nil
}

// castFile hands a TV the film that was given to it, and nothing else.
func (a *App) castFile(w http.ResponseWriter, r *http.Request) {
	key, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	var c *casting
	a.casts.mu.Lock()
	for _, one := range a.casts.playing {
		if one.key == key && key != "" {
			c = one
		}
	}
	a.casts.mu.Unlock()
	if c == nil || r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	c.mu.Lock()
	play, piped, from := c.play, c.piped, c.from
	c.mu.Unlock()
	if play == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("transferMode.dlna.org", "Streaming")
	server := play.on.Conn()
	if !piped {
		h := play.on.Headers(play.Device)
		h.Set("Accept", "*/*")
		if v := r.Header.Get("Range"); v != "" {
			h.Set("Range", v)
		}
		res, err := send(r.Context(), server.client(), r.Method, server.URL+play.Entry, h, nil)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer res.Body.Close()
		for _, name := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
			if v := res.Header.Get(name); v != "" {
				w.Header().Set(name, v)
			}
		}
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Accept-Ranges", "none")
	if r.Method == "HEAD" {
		return
	}
	list, err := openPieces(r.Context(), play.on, play)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	c.mu.Lock()
	if c.play == play {
		c.from = list.skip(from)
	}
	c.mu.Unlock()
	for {
		at, err := list.next(r.Context())
		if err != nil {
			return
		}
		res, err := list.get(r.Context(), at, 3*time.Minute)
		if err != nil {
			panic(http.ErrAbortHandler) // half a film must not look like a whole one
		}
		_, err = io.Copy(w, res.Body)
		res.Body.Close()
		if err != nil {
			return
		}
	}
}

// ---------- while it plays

const castBeat = 10 * time.Second

// follow keeps an eye on the TV until the film is over there.
func (a *App) follow(ctx context.Context, c *casting) {
	defer func() {
		c.mu.Lock()
		a.letGo(c)
		c.remote.close()
		c.mu.Unlock()
		a.casts.mu.Lock()
		if a.casts.playing[c.tv.ID] == c {
			delete(a.casts.playing, c.tv.ID)
		}
		a.casts.mu.Unlock()
		a.busy()
	}()
	tick, began := time.NewTicker(time.Second), time.Now()
	var lost, told time.Time
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case o := <-c.orders:
			c.mu.Lock()
			err := a.obey(ctx, c, o)
			c.mu.Unlock()
			if o.Do == "stop" {
				return
			}
			if err != nil {
				log.Printf("a TV didn't do it: %s", explain(err))
			}
			if o.Do == "tracks" || o.Do == "quality" {
				began, told = time.Now(), time.Time{}
			}
			continue
		case <-tick.C:
		}
		one, cancel := context.WithTimeout(ctx, 8*time.Second)
		now, err := c.remote.state(one)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if lost.IsZero() {
				lost = time.Now()
			} else if time.Since(lost) > time.Minute { // it's off, or on another network
				return
			}
			continue
		}
		lost = time.Time{}
		c.mu.Lock()
		if c.piped {
			now.at += c.from
			now.length = c.item.Length
		}
		now.length = cmp.Or(now.length, c.item.Length)
		ran := c.now.at > 0 && time.Since(began) > 3*time.Second
		switch {
		case now.failed && !c.plain, now.left && !ran && !c.plain && time.Since(began) < 30*time.Second:
			c.plain, began, told = true, time.Now(), time.Time{}
			err = a.begin(ctx, c, c.now.at)
		case now.failed, now.left:
			c.mu.Unlock()
			return
		case now.over:
			c.now.at = now.length
			var next *Item
			if next, err = c.next(ctx); err == nil && next == nil {
				c.mu.Unlock()
				return
			}
			if err == nil {
				a.letGo(c)
				told = time.Time{}
				c.plain = c.plain && sameFormat(c.item, next) // another kind of file may well play as it is
				c.item, c.want.ID, c.now, began = next, next.ID, tvState{volume: now.volume, loading: true}, time.Now()
				err = a.begin(ctx, c, 0)
			}
		default:
			if now.loading && now.at == 0 {
				now.at = c.now.at // until it says where it is
			}
			c.now, c.said = now, time.Now()
			if play := c.play; play != nil && time.Since(told) > castBeat && now.at > 0 {
				told = time.Now()
				at := Place{At: now.at, Length: now.length, Paused: now.paused}
				go func() {
					ctx, cancel := context.WithTimeout(ctx, castBeat)
					defer cancel()
					play.on.Ping(ctx, play)
					play.remember(ctx, at, false)
				}()
				a.hub.keepPlay(play)
			}
		}
		c.mu.Unlock()
		if err != nil {
			log.Printf("a TV stopped: %s", explain(err))
			return
		}
	}
}

// kbps is what to ask for: the original unless someone chose less, or 1080p, which every TV shows, once this one couldn't play it.
func (c *casting) kbps() int {
	if c.plain && c.want.Kbps == 0 {
		return 8000
	}
	return c.want.Kbps
}

// sameFormat says whether a TV that can't show one of them can't show the other either.
func sameFormat(a, b *Item) bool {
	return a.File != nil && b.File != nil && a.File.Container == b.File.Container && a.File.Video == b.File.Video && a.File.Range == b.File.Range
}

// keepPlay keeps a play from being forgotten while a TV has it.
func (h *Hub) keepPlay(p *Play) { h.mu.Lock(); p.used = time.Now(); h.mu.Unlock() }

// next is the episode after this one, with the same languages. Call with c.mu held.
func (c *casting) next(ctx context.Context) (*Item, error) {
	if c.item.Kind != "episode" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	show, err := c.on.Item(ctx, c.item.Poster)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(show.Episodes, func(e Episode) bool { return e.ID == c.item.ID })
	if at < 0 || at+1 >= len(show.Episodes) {
		return nil, nil
	}
	next, err := c.on.Item(ctx, show.Episodes[at+1].ID)
	if err != nil {
		return nil, err
	}
	next.Server, next.ServerName = c.item.Server, c.item.ServerName
	like := func(id string, from, to []Track) string {
		if i := slices.IndexFunc(from, func(t Track) bool { return t.ID == id }); id != "" && i >= 0 {
			if n := slices.IndexFunc(to, func(t Track) bool { return t.Label == from[i].Label }); n >= 0 {
				return to[n].ID
			}
			if n := slices.IndexFunc(to, func(t Track) bool { return t.Lang == from[i].Lang }); n >= 0 {
				return to[n].ID
			}
		}
		return ""
	}
	c.want.File = next.Version
	c.want.Audio, c.want.Sub = like(c.want.Audio, c.item.Audio, next.Audio), like(c.want.Sub, c.item.Subs, next.Subs)
	return next, nil
}

// obey does what someone asks. Call with c.mu held.
func (a *App) obey(ctx context.Context, c *casting, o order) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch o.Do {
	case "play", "pause":
		c.now.paused, c.said = o.Do == "pause", time.Now()
		return c.remote.do(ctx, o.Do, 0)
	case "stop":
		return c.remote.do(ctx, "stop", 0)
	case "seek":
		if o.At == nil {
			return errBadID
		}
		to := max(0, min(*o.At, c.now.length))
		c.now.at, c.said, c.now.loading = to, time.Now(), true
		if c.piped {
			return a.begin(ctx, c, to)
		}
		return c.remote.do(ctx, "seek", to)
	case "volume":
		if o.To == nil {
			return errBadID
		}
		c.now.volume = max(0, min(*o.To, 1))
		return c.remote.do(ctx, "volume", c.now.volume)
	case "quality":
		if o.To == nil {
			return errBadID
		}
		c.want.Kbps = max(0, int(*o.To))
	case "tracks":
		if o.Audio != nil {
			c.want.Audio = *o.Audio
		}
		if o.sub {
			c.want.Sub = ""
			if o.Sub != nil {
				c.want.Sub = *o.Sub
			}
		}
	default:
		return errBadID
	}
	return a.begin(ctx, c, c.place())
}

func (c *casting) place() float64 {
	if c.now.paused || c.now.loading || c.said.IsZero() {
		return c.now.at
	}
	return min(c.now.at+time.Since(c.said).Seconds(), c.now.length)
}

// ---------- what the pages ask

func (a *App) castList(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	s := a.casts
	if r.URL.Query().Has("look") {
		done := s.look()
		if r.URL.Query().Get("look") == "wait" {
			select {
			case <-done:
			case <-r.Context().Done():
			}
		}
	}
	s.mu.Lock()
	tvs, playing := []object{}, map[string]*casting{}
	for id, t := range s.tvs {
		if c := s.playing[id]; c != nil && c.user == u.ID {
			playing[id] = c
		} else if time.Since(t.seen) > tvAway {
			continue
		}
		tvs = append(tvs, object{"id": id, "name": t.Name, "how": t.Kind, "taken": s.playing[id] != nil && playing[id] == nil})
	}
	searching := s.looking != nil
	s.mu.Unlock()
	slices.SortFunc(tvs, func(a, b object) int {
		return cmp.Or(strings.Compare(a["name"].(string), b["name"].(string)), strings.Compare(a["id"].(string), b["id"].(string)))
	})
	for _, t := range tvs {
		c := playing[t["id"].(string)]
		if c == nil {
			continue
		}
		if !c.mu.TryLock() {
			s.mu.Lock()
			if c.shown != nil {
				t["state"] = c.shown
			}
			s.mu.Unlock()
			continue
		}
		list := func(all []Track, most int) [][2]string {
			out := [][2]string{}
			for _, one := range all[:min(len(all), most)] {
				out = append(out, [2]string{one.ID, short(one.Label, 60)})
			}
			return out
		}
		i, audio := c.item, c.want.Audio
		if audio == "" {
			for _, one := range i.Audio {
				if one.Default || len(i.Audio) == 1 {
					audio = one.ID
				}
			}
		}
		state := object{"server": i.Server, "id": i.ID, "title": titleOf(i), "poster": i.Poster, "at": c.place(), "length": c.now.length, "paused": c.now.paused || c.now.loading, "rate": 1, "volume": c.now.volume, "quality": c.kbps(),
			"audio": audio, "sub": nil, "sounds": list(i.Audio, 20), "texts": list(i.Subs, 60), "group": "", "lead": false, "loading": c.now.loading}
		if c.want.Sub != "" {
			state["sub"] = c.want.Sub
		}
		c.mu.Unlock()
		t["state"] = state
		s.mu.Lock()
		c.shown = state
		s.mu.Unlock()
	}
	return object{"tvs": tvs, "looking": searching}, nil
}

func (a *App) castPlay(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		TV string
		At float64
		playRequest
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	on, err := u.all.find(d.Server, d.ID, d.Audio, d.Sub, d.File)
	if err != nil || d.ID == "" || !(d.At >= 0) {
		return nil, errBadID
	}
	s := a.casts
	s.mu.Lock()
	to, ok := s.tvs[d.TV]
	before := s.playing[d.TV]
	s.mu.Unlock()
	if !ok {
		return nil, userError("That TV isn't here any more")
	}
	item, err := on.Item(aboutFile(r.Context(), d.File), d.ID)
	if err != nil {
		return nil, err
	}
	item.Server, item.ServerName = on.Conn().ID, on.Conn().Name
	if before != nil {
		before.stop()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	way, err := reach(ctx, to)
	if err != nil {
		return nil, userError(to.Name + " doesn't answer. Check that it's on, and on the same network")
	}
	d.Draw = false
	c := &casting{tv: to, user: u.ID, on: on, want: d.want(r, u), item: item, key: strings.ToLower(randomKey()), remote: way, orders: make(chan order, 20)}
	c.now.at, c.now.loading = d.At, true
	c.now.length = item.Length
	c.now.volume = .5
	if st, err := way.state(ctx); err == nil && st.volume > 0 {
		c.now.volume = st.volume
	}
	s.mu.Lock()
	s.playing[to.ID] = c // before the TV asks for it
	s.mu.Unlock()
	run, stop := context.WithCancel(context.Background())
	c.stop = stop
	c.mu.Lock()
	if err = a.begin(ctx, c, d.At); err != nil && !c.plain && ctx.Err() == nil {
		c.plain = true
		err = a.begin(ctx, c, d.At)
	}
	c.mu.Unlock()
	if err != nil {
		stop()
		go a.follow(run, c) // tidies up
		var says userError
		if errors.As(err, &says) {
			return nil, err
		}
		log.Printf("a TV didn't take a film: %v", explain(err))
		return nil, userError(to.Name + " couldn't play this")
	}
	go a.follow(run, c)
	a.busy()
	return object{}, nil
}

func reach(ctx context.Context, t tv) (remote, error) {
	if t.Kind == "dlna" {
		return newDLNA(ctx, t)
	}
	return newCast(ctx, t)
}

func (a *App) castDo(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		To    []string
		Order json.RawMessage
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	var o order
	var said map[string]any
	if json.Unmarshal(d.Order, &o) != nil || json.Unmarshal(d.Order, &said) != nil {
		return nil, errBadID
	}
	_, o.sub = said["sub"]
	for _, id := range []*string{o.Audio, o.Sub} {
		if id != nil && *id != "" && !validID.MatchString(*id) {
			return nil, errBadID
		}
	}
	sent := 0
	for _, id := range d.To {
		a.casts.mu.Lock()
		c := a.casts.playing[id]
		a.casts.mu.Unlock()
		if c != nil && c.user == u.ID {
			select {
			case c.orders <- o:
				sent++
			default:
			}
		}
	}
	if sent == 0 {
		return nil, userError("Nothing plays there any more")
	}
	return object{"sent": sent}, nil
}

// castHere takes TVs that the app found. An iPhone only lets the app itself look.
func (a *App) castHere(w http.ResponseWriter, r *http.Request, _ *User) (any, error) {
	var d struct {
		Found []struct{ ID, Name, Model, Address string }
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	for _, f := range d.Found[:min(len(d.Found), 50)] {
		host, _, err := net.SplitHostPort(f.Address)
		if ip := net.ParseIP(host); err != nil || ip == nil || !onNetwork(ip) || !validID.MatchString(f.ID) || f.Name == "" {
			continue
		}
		a.casts.mu.Lock()
		a.casts.tvs[f.ID] = tv{ID: f.ID, Name: short(f.Name, 60), Kind: "chromecast", Model: short(f.Model, 60), at: f.Address, seen: time.Now()}
		a.casts.mu.Unlock()
	}
	return object{}, nil
}

func (a *App) castRoutes(mux *http.ServeMux) {
	if a.local == nil || runtime.GOOS == "js" { // a TV app has no way to a network
		return
	}
	a.casts = &casts{tvs: map[string]tv{}, playing: map[string]*casting{}}
	mux.Handle("GET /api/cast", a.member(a.castList))
	mux.Handle("POST /api/cast/found", a.member(a.castHere))
	mux.Handle("POST /api/cast/play", a.member(a.castPlay))
	mux.Handle("POST /api/cast/do", a.member(a.castDo))
}

// busy tells the app around this what plays on TVs, so Android lets Mizly run while its screen is off.
func (a *App) busy() {
	a.casts.mu.Lock()
	defer a.casts.mu.Unlock()
	names := []string{}
	for _, c := range a.casts.playing {
		names = append(names, c.tv.Name)
	}
	slices.Sort(names)
	fmt.Printf("casting %s\n", strings.NewReplacer("\n", " ", "\r", " ").Replace(strings.Join(names, ", ")))
}
