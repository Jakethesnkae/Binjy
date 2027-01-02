package main

// Plays, watch-together rooms, and asking every server at once.

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const keep = 12 * time.Hour

var (
	validID   = regexp.MustCompile(`^[\w-]{1,128}$`)
	errGone   = errors.New("gone")
	errBadID  = userError("Unknown server or item")
	uriInLine = regexp.MustCompile(`URI="([^"]*)"`)
)

type Problem struct {
	Server string `json:"server"`
	Error  string `json:"error"`
	// Expired is the kind of server when this person's own sign-in there no longer works, so the page can offer a new one.
	Expired string `json:"expired,omitempty"`
	// At is where this person's own server was at home, when it only answers there and none of their screens is there.
	At   string `json:"at,omitempty"`
	Type string `json:"type,omitempty"`
	id   string
}

type Hub struct {
	mu sync.Mutex
	// shortcut: rooms live in memory, so a restart ends them; store them if that ever matters
	plays map[string]*Play
	rooms map[string]*Room
	subs  map[string]*subJob

	started time.Time
	homes   map[string][]*device // everyone's own screens, by account
	flow    meter
	carried atomic.Int64 // bytes of video that went through here instead of straight to the viewer
	counted int64        // how much of that is in hours
	hours   []*hour      // the last week, oldest first
}

func newHub() *Hub {
	return &Hub{plays: map[string]*Play{}, rooms: map[string]*Room{}, homes: map[string][]*device{}, subs: map[string]*subJob{}, started: time.Now()}
}

// sources are the servers one person may use.
type sources []Adapter

func (all sources) find(server string, ids ...string) (Adapter, error) {
	for _, id := range ids {
		if id != "" && !validID.MatchString(id) {
			return nil, errBadID
		}
	}
	for _, a := range all {
		if a.Conn().ID == server {
			return a, nil
		}
	}
	return nil, errBadID
}

// same is this person's own sign-in to the media server that c is on, or nil. People may use different addresses for it.
func (all sources) same(ctx context.Context, c *Connection) Adapter {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, a := range all {
		if a.Conn().Own && a.Conn().Type == c.Type && a.Conn().URL == c.URL {
			return a
		}
	}
	id := ""
	for _, a := range all {
		if !a.Conn().Own || a.Conn().Type != c.Type {
			continue
		}
		if id == "" {
			if id = c.serverID(ctx); id == "" {
				return nil
			}
		}
		if a.Conn().serverID(ctx) == id {
			return a
		}
	}
	return nil
}

type job[T any] struct {
	on  Adapter
	run func(context.Context) (T, error)
}

// gather runs every job at once and keeps their order. One failing server never hides the others.
func gather[T any](ctx context.Context, jobs []job[T]) ([]T, []Problem) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	results, errs := make([]T, len(jobs)), make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() {
			defer func() { // a mistake with one server must not stop Mizly for everyone
				if e := recover(); e != nil {
					log.Printf("%v\n%s", e, debug.Stack())
					errs[i] = errors.New("crashed")
				}
			}()
			results[i], errs[i] = j.run(ctx)
		})
	}
	wg.Wait()
	problems := []Problem{}
	for i, err := range errs {
		if err != nil {
			c := jobs[i].on.Conn()
			log.Printf("%s: %s", c.Name, explain(err))
			p := Problem{Server: c.Name, Error: explain(err), id: c.ID}
			if c.Own && errors.Is(err, errNotHome) {
				_, p.At = c.home()
				p.Type = c.Type
			}
			if c.Own && errors.Is(err, statusError(401)) {
				p.Expired = c.Type
			}
			problems = append(problems, p)
			results[i] = *new(T)
		}
	}
	return results, problems
}

func tag(a Adapter, cards []Card) []Card {
	for i := range cards {
		cards[i].Server, cards[i].ServerName = a.Conn().ID, a.Conn().Name
	}
	return cards
}

// homePart is what one server has for Home.
type homePart struct {
	libraries []Library
	rows      []Row
	problems  []Problem
	at        time.Time
}

// homeParts has what each server had for somebody the last time, for when it's slow.
var homeParts struct {
	sync.Mutex
	all map[string]homePart
}

const homePatience, homeKept = 2500 * time.Millisecond, time.Hour

// inTime gives what the server had last time if it takes long to answer now. The new answer is there for the next time.
func inTime(a Adapter, run func(context.Context, []Library) (homePart, error)) func(context.Context) (homePart, error) {
	c := a.Conn()
	key := strings.Join([]string{c.ID, c.URL, c.UserID, c.Token}, " ")
	if k, ok := a.(*forKids); ok {
		key += " kids " + strconv.Itoa(k.most)
	}
	return func(ctx context.Context) (homePart, error) {
		homeParts.Lock()
		last, known := homeParts.all[key]
		homeParts.Unlock()
		known = known && time.Since(last.at) < homeKept
		type answer struct {
			part homePart
			err  error
		}
		done := make(chan answer, 1)
		cancel := func() {}
		if known { // it may take its time, without anybody waiting
			ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		}
		go func() {
			defer cancel()
			defer func() {
				if e := recover(); e != nil {
					log.Printf("%v\n%s", e, debug.Stack())
					done <- answer{err: errors.New("crashed")}
				}
			}()
			got, err := run(ctx, last.libraries)
			if err == nil && len(got.problems) == 0 {
				got.at = time.Now()
				homeParts.Lock()
				if homeParts.all == nil || len(homeParts.all) > 500 {
					homeParts.all = map[string]homePart{}
				}
				homeParts.all[key] = got
				homeParts.Unlock()
			}
			done <- answer{got, err}
		}()
		if !known {
			got := <-done
			return got.part, got.err
		}
		select {
		case got := <-done:
			return got.part, got.err
		case <-time.After(homePatience):
			return last, nil
		}
	}
}

func (all sources) Home(ctx context.Context) object {
	// Each server goes through both rounds by itself, so one that doesn't answer takes no time from the others.
	var ask []job[homePart]
	for _, a := range all {
		ask = append(ask, job[homePart]{a, inTime(a, func(ctx context.Context, before []Library) (homePart, error) {
			_, isPlex := a.(*Plex)
			ask := func(libraries []Library) ([][]Row, []Problem) {
				var jobs []job[[]Row]
				for _, run := range a.Rows(libraries) {
					jobs = append(jobs, job[[]Row]{a, run})
				}
				return gather(ctx, jobs)
			}
			var groups [][]Row
			var problems []Problem
			early := make(chan struct{})
			ahead := isPlex || len(before) > 0 // both at once: Plex makes its rows without knowing the libraries, and the others most likely have the same ones as before
			if ahead {
				go func() { defer close(early); groups, problems = ask(before) }()
			}
			libraries, err := a.Libraries(ctx)
			if err != nil {
				return homePart{}, err
			}
			if ahead {
				<-early
			}
			if !ahead || !isPlex && !slices.EqualFunc(before, libraries, func(a, b Library) bool { return a.ID == b.ID && a.Title == b.Title && a.Kind == b.Kind }) {
				groups, problems = ask(libraries)
			}
			c := a.Conn()
			for i := range libraries {
				libraries[i].Server, libraries[i].ServerName = c.ID, c.Name
			}
			got := homePart{libraries: libraries, problems: problems}
			for _, r := range slices.Concat(groups...) {
				if len(r.Items) > 0 {
					got.rows = append(got.rows, Row{r.Title, c.Name, tag(a, r.Items)})
				}
			}
			return got, nil
		})})
	}
	found, problems := gather(ctx, ask)
	libraries, rows := []Library{}, []Row{}
	for _, f := range found {
		libraries, rows, problems = append(libraries, f.libraries...), append(rows, f.rows...), append(problems, f.problems...)
	}
	// Everyone's unfinished titles come first, whichever server they are on.
	slices.SortStableFunc(rows, func(a, b Row) int { return rank(a) - rank(b) })
	return object{"servers": len(all), "libraries": libraries, "rows": rows, "errors": problems}
}

func rank(r Row) int {
	if r.Title == "Continue Watching" {
		return 0
	}
	return 1
}

func (all sources) Search(ctx context.Context, text string) any {
	var ask []job[[]Card]
	for _, a := range all {
		ask = append(ask, job[[]Card]{a, func(ctx context.Context) ([]Card, error) { return a.Search(ctx, text) }})
	}
	found, problems := gather(ctx, ask)
	items := []Card{}
	for n, cards := range found {
		items = append(items, tag(all[n], cards)...)
	}
	return object{"items": items, "errors": problems}
}

func (all sources) Activity(ctx context.Context) any {
	var ask []job[[]Watching]
	for _, a := range all {
		ask = append(ask, job[[]Watching]{a, a.Playing})
	}
	found, problems := gather(ctx, ask)
	items := []Watching{}
	for n, list := range found {
		for _, w := range list {
			w.Server, w.ServerName = all[n].Conn().ID, all[n].Conn().Name
			items = append(items, w)
		}
	}
	return object{"items": items, "errors": problems}
}

func (h *Hub) prune() { // call with mu held
	old := time.Now().Add(-keep)
	for k, p := range h.plays {
		if p.used.Before(old) {
			delete(h.plays, k)
		}
	}
	for k, j := range h.subs {
		if j.idle(time.Hour) {
			j.remove()
			delete(h.subs, k)
		}
	}
	for k, r := range h.rooms {
		if r.used.Before(old) && len(r.members) == 0 {
			delete(h.rooms, k)
		}
	}
}

// How much one account may have at once. More than anyone needs, and too little to fill the memory with.
const mostPlays, mostRooms = 30, 10

// thin makes place for one more of this account's by dropping the one that was used longest ago.
func thin[T any](all map[string]T, most int, about func(T) (user string, used time.Time), user string) {
	n, oldest, since := 0, "", time.Now()
	for key, one := range all {
		if whose, used := about(one); whose == user {
			if n++; !used.After(since) {
				oldest, since = key, used
			}
		}
	}
	if n >= most {
		delete(all, oldest)
	}
}

func (h *Hub) StartPlay(ctx context.Context, a Adapter, w Want) (object, *Play, error) {
	if w.Kbps != 0 {
		w.Kbps = max(w.Kbps, 500)
	}
	w.Draw = w.Draw && canExtract
	// The media server lists every device it has seen, so a browser or app keeps the same name. Each play has one of its own too,
	// so two of them never share or kill one conversion.
	who := rand.Text() // a page from before this was asked
	if w.Device != "" {
		sum := sha256.Sum256([]byte(w.Device))
		who = "mizly-" + hex.EncodeToString(sum[:12])
	}
	w.Device = who + "~" + rand.Text() + "." + cmp.Or(w.On, "web") + "?" + w.About
	play, err := a.Play(ctx, w)
	if err != nil {
		return nil, nil, err
	}
	if !w.Extra {
		play.trackers = w.trackers
	}
	play.on, play.user, play.item, play.Device, play.screen, play.used = a, w.User, w.ID, w.Device, cmp.Or(w.On, "web"), time.Now()
	if limit := cmp.Or(w.Kbps, convertKbps); play.How == "convert" && (play.kbps == 0 || play.kbps > limit) {
		play.kbps = limit
	}
	key := rand.Text()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	thin(h.plays, mostPlays, func(p *Play) (string, time.Time) { return p.user, p.used }, w.User)
	h.plays[key] = play
	path, _, _ := strings.Cut(play.Entry, "?")
	answer := object{"play": key, "url": "/play/" + key + path, "hls": play.HLS, "how": play.How, "subs": play.Subs != nil}
	if left := h.room(); left != "" {
		answer["left"] = left // only matters to someone who can't get it straight from the server
	}
	if play.Why != "" {
		answer["why"] = play.Why
	}
	if play.Cant != "" {
		answer["cant"] = play.Cant
	}
	if play.Pick != nil {
		answer["pick"] = play.Pick
	}
	return answer, play, nil
}

// StartOwn is StartPlay for the person whose sign-in this is, unless it is shared with them.
func (h *Hub) StartOwn(ctx context.Context, a Adapter, w Want) (object, error) {
	answer, play, err := h.StartPlay(ctx, a, w)
	if err != nil {
		return nil, err
	}
	play.mine = a.Conn().Own && !w.Extra
	if a.Conn().Type == "device" { // the player gets it from here, wherever this is
		answer["here"] = true
		return answer, nil
	}
	if at := play.direct(ctx); at != "" {
		answer["direct"], answer["base"] = at, a.Conn().URL
	}
	if words := play.ownWords(); words != nil && play.mine {
		answer["plex"] = words
	}
	if w.can("home") {
		if at := play.near(ctx); at != nil {
			answer["home"] = at
		}
	}
	return answer, nil
}

// abouts holds what each server said about itself, by address, because that hardly ever changes. It does when a router gives out new addresses, so it's asked again after a while.
var abouts sync.Map

var aboutLasts = 15 * time.Minute

// near is what an app needs to get this play inside the home: which server to look for, where it may be, and what to ask it.
// Like direct it holds the person's own sign-in. The app only uses it once a server with this id has answered there.
func (p *Play) near(ctx context.Context) object {
	at := p.on.Conn().near(ctx)
	if at != nil {
		at["at"] = p.signed()
	}
	return at
}

// near says which server to look for in the home, and where it may be.
func (c *Connection) near(ctx context.Context) object {
	if !c.Own {
		return nil
	}
	type about struct {
		id    string
		at    []string
		asked time.Time
	}
	known, ok := abouts.Load(c.URL)
	said, _ := known.(about)
	if !ok || time.Since(said.asked) > aboutLasts {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		id, at := c.about(ctx)
		if id == "" && !ok {
			return nil
		}
		if id != "" {
			if _, inside := c.home(); inside != "" {
				at = append(at, inside)
			}
			said.id, said.at = id, append(at, c.URL)
		} // without an answer, what it said before has to do
		said.asked = time.Now()
		abouts.Store(c.URL, said)
	}
	return object{"type": c.Type, "id": said.id, "tried": slices.Concat(c.Home, said.at)}
}

// signed is this play's path on the media server, with the sign-in.
func (p *Play) signed() string {
	path, query, _ := strings.Cut(p.Entry, "?")
	q, _ := url.ParseQuery(query)
	for name, v := range p.on.Pass(p.Device) {
		q[name] = v
	}
	return path + "?" + q.Encode()
}

// alsoPublic lists hosts that count as public in tests.
var alsoPublic string

// direct is where the person's own browser can get this play without Mizly in between, or "".
// Only for their own sign-in, because the address holds it. A server on a private network is left out:
// Mizly is then on that network too, and a browser would ask people for permission to look around in theirs.
func (p *Play) direct(ctx context.Context) string {
	c := p.on.Conn()
	if !c.public(ctx) {
		return ""
	}
	return c.URL + p.signed()
}

func onInternet(ctx context.Context, server *url.URL) bool {
	if inPage != nil || slices.Contains(strings.Split(alsoPublic, ","), server.Host) { // in a TV app, the page got its answers from there itself
		return true
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", server.Hostname())
	return err == nil && len(ips) > 0 && !slices.ContainsFunc(ips, func(ip netip.Addr) bool { return !publicAddress(ip.Unmap()) })
}

func (h *Hub) play(key string) (*Play, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.plays[key]
	if p == nil {
		return nil, errGone
	}
	p.used = time.Now()
	return p, nil
}

// target is the media server address for a requested piece of a play, or errGone if it isn't part of it.
func (p *Play) target(path, query string) (string, error) {
	entry, _, _ := strings.Cut(p.Entry, "?")
	if path == entry {
		return p.Entry, nil // the stored query, so a guest can't point it at another title
	}
	inside := p.Prefix != "" && len(path) > len(p.Prefix) && strings.EqualFold(path[:len(p.Prefix)], p.Prefix)
	if !inside || strings.Contains(path, "..") || strings.Contains(path, "//") || strings.ContainsAny(path, `%\`) {
		return "", errGone
	}
	if query != "" {
		path += "?" + query
	}
	return path, nil
}

// rewritePlaylist sends absolute addresses back through the hub, and never hands out the server token.
func rewritePlaylist(text, server, hub, token string) string {
	local := func(u string) string {
		u = strings.TrimPrefix(u, server)
		if strings.HasPrefix(u, "/") {
			return hub + u
		}
		return u
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "#") {
			lines[i] = uriInLine.ReplaceAllStringFunc(line, func(m string) string { return `URI="` + local(m[5:len(m)-1]) + `"` })
		} else if line != "" {
			lines[i] = local(line)
		}
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), token, "")
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
