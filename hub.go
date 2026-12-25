package main

// Plays, watch-together rooms, and asking every server at once.

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	id     string
}

type member struct {
	id, name string
	seen     time.Time
}

type Room struct {
	on                    Adapter
	id, title, audio, sub string
	playing               bool
	pos                   float64
	at, used              time.Time
	members               []member
}

type Hub struct {
	mu sync.Mutex
	// shortcut: rooms live in memory, so a restart ends them; store them if that ever matters
	plays map[string]*Play
	rooms map[string]*Room
	subs  map[string]*subJob
}

func newHub() *Hub {
	return &Hub{plays: map[string]*Play{}, rooms: map[string]*Room{}, subs: map[string]*subJob{}}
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
		wg.Go(func() { results[i], errs[i] = j.run(ctx) })
	}
	wg.Wait()
	problems := []Problem{}
	for i, err := range errs {
		if err != nil {
			c := jobs[i].on.Conn()
			log.Printf("%s: %s", c.Name, explain(err))
			problems = append(problems, Problem{c.Name, explain(err), c.ID})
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

func (all sources) Home(ctx context.Context) any {
	var ask []job[[]Library]
	for _, a := range all {
		ask = append(ask, job[[]Library]{a, a.Libraries})
	}
	found, problems := gather(ctx, ask)
	libraries := []Library{}
	var rowJobs []job[[]Row]
	for n, a := range all {
		c := a.Conn()
		if slices.ContainsFunc(problems, func(p Problem) bool { return p.id == c.ID }) {
			continue
		}
		for i := range found[n] {
			found[n][i].Server, found[n][i].ServerName = c.ID, c.Name
		}
		libraries = append(libraries, found[n]...)
		for _, run := range a.Rows(found[n]) {
			rowJobs = append(rowJobs, job[[]Row]{a, run})
		}
	}
	groups, more := gather(ctx, rowJobs)
	rows := []Row{}
	for i, group := range groups {
		a := rowJobs[i].on
		for _, r := range group {
			if len(r.Items) > 0 {
				rows = append(rows, Row{r.Title, a.Conn().Name, tag(a, r.Items)})
			}
		}
	}
	// Everyone's unfinished titles come first, whichever server they are on.
	slices.SortStableFunc(rows, func(a, b Row) int { return rank(a) - rank(b) })
	return object{"servers": len(all), "libraries": libraries, "rows": rows, "errors": append(problems, more...)}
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
		if r.used.Before(old) {
			delete(h.rooms, k)
		}
	}
}

func (h *Hub) StartPlay(ctx context.Context, a Adapter, w Want) (any, error) {
	if w.Kbps != 0 {
		w.Kbps = max(w.Kbps, 500)
	}
	w.Draw = w.Draw && canExtract
	w.Device = rand.Text() // one per viewer, so two people never share or kill one conversion
	play, err := a.Play(ctx, w)
	if err != nil {
		return nil, err
	}
	play.on, play.Device, play.used = a, w.Device, time.Now()
	key := rand.Text()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	h.plays[key] = play
	path, _, _ := strings.Cut(play.Entry, "?")
	return object{"play": key, "url": "/play/" + key + path, "hls": play.HLS, "how": play.How, "subs": play.Subs != nil}, nil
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

func (h *Hub) NewRoom(a Adapter, id, title, audio, sub string) any {
	key, now := rand.Text(), time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	h.rooms[key] = &Room{on: a, id: id, title: short(title, 200), audio: audio, sub: sub, at: now, used: now}
	return object{"room": key}
}

func (h *Hub) JoinPlay(ctx context.Context, room string, w Want) (any, error) {
	h.mu.Lock()
	r := h.rooms[room]
	h.mu.Unlock()
	if r == nil {
		return nil, errGone
	}
	w.ID, w.Audio, w.Sub = r.id, r.audio, r.sub // these never change after the room is made
	return h.StartPlay(ctx, r.on, w)
}

type change struct {
	Playing bool    `json:"playing"`
	Pos     float64 `json:"pos"`
}

func (h *Hub) Sync(key, id, name string, set *change) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, now := h.rooms[key], time.Now()
	if r == nil {
		return nil, errGone
	}
	if set != nil {
		if set.Pos < 0 || math.IsNaN(set.Pos) || math.IsInf(set.Pos, 0) {
			return nil, userError("Bad position")
		}
		r.playing, r.pos, r.at = set.Playing, set.Pos, now
	}
	r.used = now
	if name = short(strings.TrimSpace(name), 30); name == "" {
		name = "Guest"
	}
	r.members = slices.DeleteFunc(r.members, func(m member) bool { return now.Sub(m.seen) > 10*time.Second })
	if i := slices.IndexFunc(r.members, func(m member) bool { return m.id == id }); i >= 0 {
		r.members[i].name, r.members[i].seen = name, now
	} else if len(r.members) < 50 {
		r.members = append(r.members, member{short(id, 40), name, now})
	}
	names := []string{}
	for _, m := range r.members {
		names = append(names, m.name)
	}
	pos := r.pos
	if r.playing {
		pos += now.Sub(r.at).Seconds()
	}
	return object{"title": r.title, "playing": r.playing, "pos": pos, "members": names}, nil
}
