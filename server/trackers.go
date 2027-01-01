package main

// Trackers keep what someone has watched, their stars and their watchlist, whichever server it was on: MetaDB, Trakt, Simkl, MDBList and AniList.
// Mizly tells them, and reads nothing from them, except on AniList how far they are.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const countsFrom = .9 // how much of a title someone has to see, as with Plex and Jellyfin

var trackerWaits = []time.Duration{0, 5 * time.Second, 30 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour} // before each try

// Variables only so that tests can stand in for them.
var traktDoor, traktAPI, simklAPI, mdbAPI = "https://auth.trakt.tv", "https://api.trakt.tv", "https://api.simkl.com", "https://api.mdblist.com"

var trackerKinds = []string{"metadb", "trakt", "simkl", "mdblist", "anilist"}

type trackers struct {
	app *App
	all []*Connection
}

func (t *trackers) of(kind string) *Connection {
	if t != nil {
		for _, c := range t.all {
			if c.Type == kind {
				return c
			}
		}
	}
	return nil
}

// trackersOf is for what someone saw without internet.
func (a *App) trackersOf(user string) *trackers {
	t := &trackers{app: a}
	for _, kind := range trackerKinds {
		if c := a.keptBy(user, func(c *kept) bool { return c.Type == kind }); c != nil {
			c.user = user
			t.all = append(t.all, c)
		}
	}
	return t
}

// ---------- what was seen

type watchedOn struct {
	on Adapter
	id string
}

func (w watchedOn) item(ctx context.Context, id string) (*Item, error) {
	if here, ok := w.on.(*onDevice); ok { // its server may be out of reach, or gone
		if id == w.id {
			return here.d.Item, nil
		}
		if here.Adapter == nil {
			return nil, errBadID
		}
	}
	return w.on.Item(ctx, id)
}

type episode struct{ season, episode int }

type seenTitle struct {
	kind string // movie or show
	ids  []string
	eps  []episode
}

// titlesOf finds what trackers have to know. The same title on several servers comes once.
func titlesOf(ctx context.Context, what string, all []watchedOn) ([]seenTitle, error) {
	var out []seenTitle
	var problems []error
	shows := map[watchedOn]*Item{}
	add := func(kind string, ids []string, more ...episode) {
		ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !publicIDs.MatchString(id) })
		if len(ids) == 0 {
			return
		}
		at := slices.IndexFunc(out, func(t seenTitle) bool {
			return t.kind == kind && slices.ContainsFunc(t.ids, func(id string) bool { return slices.Contains(ids, id) })
		})
		if at < 0 {
			at, out = len(out), append(out, seenTitle{kind: kind, ids: ids})
		}
		for _, e := range more {
			if e.season > 0 && e.episode > 0 && !slices.Contains(out[at].eps, e) { // specials have other numbers everywhere
				out[at].eps = append(out[at].eps, e)
			}
		}
	}
	plays := what == "watched" || what == "unwatched"
	for _, one := range all {
		i, err := one.item(ctx, one.id)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		switch i.Kind {
		case "movie":
			add("movie", i.IDs)
		case "show":
			var eps []episode
			for _, e := range i.Episodes {
				if plays && e.Season != nil && e.Episode != nil {
					eps = append(eps, episode{*e.Season, *e.Episode})
				}
			}
			add("show", i.IDs, eps...)
		case "episode":
			var e episode
			if n, _ := fmt.Sscanf(i.Code, "S%d E%d", &e.season, &e.episode); n != 2 || !plays {
				continue // stars go with a whole title
			}
			at := watchedOn{one.on, i.Poster} // an episode has its show's poster
			if shows[at] == nil {
				if shows[at], err = one.item(ctx, i.Poster); err != nil {
					problems = append(problems, err)
					continue
				}
			}
			add("show", shows[at].IDs, e)
		}
	}
	if plays { // a show without an episode says nothing
		out = slices.DeleteFunc(out, func(t seenTitle) bool { return t.kind == "show" && len(t.eps) == 0 })
	}
	return out, errors.Join(problems...)
}

// ---------- telling

// tell does it on the side, so nobody waits for it. It takes the words of Adapter.Mark.
func (t *trackers) tell(what string, stars float64, all ...watchedOn) {
	if t == nil || len(t.all) == 0 || len(all) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		titles, err := titlesOf(ctx, what, all)
		if err != nil {
			log.Print("A title couldn't be read for the trackers: ", explain(err))
		}
		if len(titles) == 0 {
			return
		}
		for _, c := range t.all {
			t.app.telling.add(c.user+" "+c.Type, func() {
				ctx := context.Background() // it ends when the tries do
				if c.Type == "metadb" {
					err := c.tellMetaDB(ctx, what, stars, titles)
					if err != nil {
						log.Print("MetaDB didn't take it: ", explain(err))
					}
				} else if c.Type == "anilist" {
					if err := t.app.tellAniList(ctx, c, what, stars, titles); err != nil {
						log.Print("AniList didn't take it: ", explain(err))
					}
				} else if err := t.app.tellTracker(ctx, c, what, stars, titles); err != nil {
					log.Print(c.Name, " didn't take it: ", explain(err))
				}
			})
		}
	}()
}

// telling has one line for each person's tracker, so what happened first also gets there first, also when it took a day.
type telling struct {
	mu    sync.Mutex
	lines map[string][]func()
}

const mostTelling = 500 // in one line. More than anyone watches in the day that a service can be away

func (t *telling) add(line string, do func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lines == nil {
		t.lines = map[string][]func(){}
	}
	busy := len(t.lines[line]) > 0
	if len(t.lines[line]) >= mostTelling {
		return
	}
	if t.lines[line] = append(t.lines[line], do); busy {
		return
	}
	go func() {
		for {
			do()
			t.mu.Lock()
			rest := t.lines[line][1:]
			if t.lines[line] = rest; len(rest) == 0 {
				delete(t.lines, line)
				t.mu.Unlock()
				return
			}
			do = rest[0]
			t.mu.Unlock()
		}
	}()
}

// track tells them once, when nearly all of a title has been seen.
func (p *Play) track(at Place) {
	if p.trackers == nil || at.Length <= 0 || at.At < at.Length*countsFrom {
		return
	}
	p.counting.Do(func() { p.trackers.tell("watched", 0, watchedOn{p.on, p.item}) })
}

// again goes on trying for a day when a service is out of reach or busy. shortcut: that ends when Mizly restarts, except for a download; keep the lines in a file if people miss it.
func again(ctx context.Context, do func() error) (err error) {
	for _, wait := range trackerWaits {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		err = do()
		var status statusError
		if err == nil || errors.As(err, &status) && status < 500 && status != 429 {
			break
		}
	}
	return err
}

// trackerPaths is where each of them takes the words of Adapter.Mark. "rate" without stars takes them away.
var trackerPaths = map[string]map[string]string{
	"trakt": {"watched": "/sync/history", "unwatched": "/sync/history/remove", "rate": "/sync/ratings", "unrate": "/sync/ratings/remove", "save": "/sync/watchlist", "unsave": "/sync/watchlist/remove"},
	// Simkl has one list for everything, so taking a title off the watchlist would also forget that it was seen. That stays with the person.
	"simkl":   {"watched": "/sync/history", "unwatched": "/sync/history/remove", "rate": "/sync/ratings", "unrate": "/sync/ratings/remove", "save": "/sync/add-to-list"},
	"mdblist": {"watched": "/sync/watched", "unwatched": "/sync/watched/remove", "rate": "/sync/ratings", "unrate": "/sync/ratings/remove", "save": "/watchlist/items/add", "unsave": "/watchlist/items/remove"},
}

func (a *App) tellTracker(ctx context.Context, c *Connection, what string, stars float64, titles []seenTitle) error {
	if what == "rate" && stars <= 0 {
		what = "unrate"
	}
	path := trackerPaths[c.Type][what]
	if path == "" {
		return nil
	}
	body := map[string][]object{}
	for _, t := range titles {
		one := object{"ids": idsFor(c.Type, t.ids)}
		switch {
		case what == "rate":
			one["rating"] = max(1, min(10, int(stars*2+.5)))
		case what == "save" && c.Type == "simkl":
			one["to"] = "plantowatch"
		case strings.HasPrefix(path, "/watchlist/"): // MDBList wants them bare there
			for k, v := range one["ids"].(object) {
				one[k] = v
			}
			delete(one, "ids")
		}
		if len(t.eps) > 0 {
			seasons := map[int][]object{}
			for _, e := range t.eps {
				seasons[e.season] = append(seasons[e.season], object{"number": e.episode})
			}
			all := []object{}
			for n, eps := range seasons {
				all = append(all, object{"number": n, "episodes": eps})
			}
			slices.SortFunc(all, func(x, y object) int { return x["number"].(int) - y["number"].(int) })
			one["seasons"] = all
		}
		body[t.kind+"s"] = append(body[t.kind+"s"], one)
	}
	return again(ctx, func() error { return a.trackerCall(ctx, c, "POST", path, body, nil) })
}

// idsFor is how they name a title: TMDB and TVDB as numbers, except on Simkl.
func idsFor(kind string, ids []string) object {
	out := object{}
	for _, id := range ids {
		from, n, _ := strings.Cut(id, ":")
		if _, has := out[from]; has {
			continue
		}
		if number, err := strconv.Atoi(n); err == nil && kind != "simkl" {
			out[from] = number
		} else {
			out[from] = n
		}
	}
	return out
}

// ---------- calling them, with a sign-in that has to be renewed now and then

// trackerKey is what a Connection has as its token. A key of MDBList is only that.
type trackerKey struct {
	Access string    `json:"access_token"`
	Again  string    `json:"refresh_token"`
	Lasts  float64   `json:"expires_in,omitempty"` // seconds, as they say it
	Until  time.Time `json:"until"`
	Key    string    `json:"key,omitempty"`
}

func (k *trackerKey) seal() string {
	if k.Lasts > 0 {
		k.Until, k.Lasts = time.Now().Add(time.Duration(k.Lasts)*time.Second), 0
	}
	raw, _ := json.Marshal(k)
	return string(raw)
}

// tokens has the newest ones, because someone who is signed in is remembered with the ones from before.
type tokens struct {
	mu    sync.Mutex
	now   map[string]trackerKey // by person and kind
	turns sync.Map              // of those, so only who asks for the same one waits while it's renewed
}

func (a *App) keyOf(ctx context.Context, c *Connection, renew bool) (trackerKey, error) {
	t, at := &a.tokens, c.user+" "+c.Type
	turn, _ := t.turns.LoadOrStore(at, &sync.Mutex{})
	turn.(*sync.Mutex).Lock() // one at a time: some of them take a refresh token only once
	defer turn.(*sync.Mutex).Unlock()
	var k trackerKey
	if json.Unmarshal([]byte(c.Token), &k) != nil {
		return k, statusError(401)
	}
	t.mu.Lock()
	newer, ok := t.now[at]
	t.mu.Unlock()
	if ok && newer.Until.After(k.Until) {
		k, renew = newer, renew && time.Until(newer.Until) < time.Hour // someone else has just renewed it
	}
	if k.Key != "" || k.Again == "" || !renew && (k.Until.IsZero() || time.Until(k.Until) > time.Hour) {
		return k, nil
	}
	fresh, err := a.trackerToken(ctx, c.Type, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {k.Again}})
	if err != nil {
		return k, err
	}
	fresh.Again = cmp.Or(fresh.Again, k.Again)
	one := *c
	one.Token = fresh.seal()
	t.mu.Lock()
	if t.now == nil {
		t.now = map[string]trackerKey{}
	}
	t.now[at] = fresh
	t.mu.Unlock()
	return fresh, a.ask(ctx, "POST", "connections?user="+url.QueryEscape(c.user), "", object{"add": object{"type": c.Type, "name": c.Name, "url": c.URL, "token": one.Token, "userId": c.UserID, "account": c.UserID}}, nil)
}

func (a *App) trackerCall(ctx context.Context, c *Connection, method, path string, body, out any) error {
	k, err := a.keyOf(ctx, c, false)
	if err != nil {
		return err
	}
	if err = a.trackerAsk(ctx, c, k, method, path, body, out); errors.Is(err, statusError(401)) && k.Again != "" {
		if k, err = a.keyOf(ctx, c, true); err == nil {
			err = a.trackerAsk(ctx, c, k, method, path, body, out)
		}
	}
	return err
}

func (a *App) trackerAsk(ctx context.Context, c *Connection, k trackerKey, method, path string, body, out any) error {
	h, with := http.Header{"User-Agent": {"Mizly/1.0"}, "Authorization": {"Bearer " + k.Access}}, url.Values{}
	if c.Type == "trakt" || c.Type == "simkl" {
		id := a.serviceIDs(ctx)[c.Type]
		if c.Type == "trakt" {
			h["trakt-api-version"], h["trakt-api-key"] = []string{"2"}, []string{id}
		} else {
			with.Set("client_id", id)
			with.Set("app-name", "mizly")
			with.Set("app-version", "1.0")
		}
	}
	if k.Key != "" {
		h.Del("Authorization")
		with.Set("apikey", k.Key)
	}
	if len(with) > 0 {
		path += "?" + with.Encode()
	}
	return fetch(ctx, anywhere, method, c.URL+path, h, body, out)
}

// ---------- connecting

var trackerNames = map[string]string{"trakt": "Trakt", "simkl": "Simkl", "mdblist": "MDBList", "anilist": "AniList"}

func trackerAt(kind string) string {
	return map[string]string{"trakt": traktAPI, "simkl": simklAPI, "mdblist": mdbAPI, "anilist": anilistAPI}[kind]
}

// deviceCode is what they answer when a device asks to be let in.
type deviceCode struct {
	Secret   string `json:"device_code"`
	Code     string `json:"user_code"`
	Page     string `json:"verification_uri"`
	PageToo  string `json:"verification_url"` // as Trakt calls it
	WithCode string `json:"verification_uri_complete"`
}

func (a *App) trackerRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/trackers", a.member(a.trackerList))
	mux.Handle("POST /api/trackers/{kind}/code", a.member(a.startTracker))
	mux.Handle("GET /api/trackers/code/{key}", a.member(a.checkTracker))
	mux.Handle("POST /api/trackers/mdblist/key", a.member(a.keyTracker))
	mux.Handle("GET /api/discord", a.member(func(_ http.ResponseWriter, r *http.Request, _ *User) (any, error) { // what Mizly is called there. The computer apps do the rest
		return object{"id": a.serviceIDs(r.Context())["discord"]}, nil
	}))
	a.serviceRoutes(mux)
}

func (a *App) trackerList(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	ids, out := a.serviceIDs(r.Context()), []object{}
	for _, kind := range trackerKinds {
		one := object{"type": kind, "code": kind == "metadb" || ids[kind] != ""}
		c := u.trackers.of(kind)
		var k trackerKey
		if c != nil && json.Unmarshal([]byte(c.Token), &k) == nil && k.Again == "" && !k.Until.IsZero() && time.Now().After(k.Until) {
			c = nil // AniList forgets apps after a year, so they connect it again
		}
		if c != nil {
			one["id"], one["account"] = c.ID, c.UserID
		}
		if c != nil || kind == "metadb" || kind == "mdblist" || ids[kind] != "" { // the others can't be connected without Mizly being known there
			out = append(out, one)
		}
	}
	return out, nil
}

func (a *App) startTracker(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	kind := r.PathValue("kind")
	name, id := trackerNames[kind], a.serviceIDs(r.Context())[kind]
	if name == "" || id == "" {
		return nil, userError("Mizly can't be connected there yet")
	}
	var got deviceCode
	var err error
	switch kind {
	case "trakt":
		err = traktPost(r.Context(), "/oauth/device/code", object{"client_id": id}, &got)
	case "simkl":
		err = postForm(r.Context(), simklAPI+"/oauth2/device", url.Values{"client_id": {id}, "scope": {"media:read media:write"}}, &got)
	case "mdblist":
		err = postForm(r.Context(), mdbAPI+"/oauth/device-authorization/", url.Values{"client_id": {id}}, &got)
	}
	if kind == "anilist" {
		if a.local != nil {
			err = fetch(r.Context(), anywhere, "POST", doorAt+"/api/join", nil, object{}, &got)
		} else {
			got, err = a.joins.start("https://" + r.Host)
		}
	}
	page := cmp.Or(got.Page, got.PageToo)
	if err != nil || got.Secret == "" || got.Code == "" || !strings.HasPrefix(page, "https://") {
		return nil, userError(name + " gave no code. Try again in a moment")
	}
	link := got.WithCode
	if !strings.HasPrefix(link, "https://") {
		link = page
	}
	key := rand.Text()
	a.keepCode(key, &quickCode{user: u.ID, secret: got.Secret, who: kind, made: time.Now()})
	return object{"key": key, "code": got.Code, "url": page, "link": link}, nil
}

func (a *App) checkTracker(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	key := r.PathValue("key")
	a.mu.Lock()
	q := a.quick[key]
	a.mu.Unlock()
	if q == nil || q.user != u.ID || trackerNames[q.who] == "" || q.c.URL != "" {
		return nil, userError("That code is too old. Start again")
	}
	k, err := a.trackerToken(r.Context(), q.who, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {q.secret}})
	if err != nil || k.Access == "" {
		return object{"approved": false}, nil // not yet
	}
	a.mu.Lock()
	delete(a.quick, key) // it works once
	a.mu.Unlock()
	return a.keepTracker(r.Context(), u, q.who, k)
}

func (a *App) keyTracker(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	if d.Key = strings.TrimSpace(d.Key); !plainKey.MatchString(d.Key) {
		return nil, userError("That isn't an MDBList key")
	}
	return a.keepTracker(r.Context(), u, "mdblist", trackerKey{Key: d.Key})
}

var plainKey = regexp.MustCompile(`^[\w-]{8,200}$`)

func (a *App) keepTracker(ctx context.Context, u *User, kind string, k trackerKey) (any, error) {
	c := Connection{Type: kind, Name: trackerNames[kind], URL: trackerAt(kind), user: u.ID}
	c.Token = k.seal()
	a.tokens.mu.Lock()
	delete(a.tokens.now, u.ID+" "+kind) // of who was connected before
	a.tokens.mu.Unlock()
	var me struct {
		User           struct{ Username, Name string }
		Username, Name string
	}
	var err error
	switch kind {
	case "trakt":
		err = a.trackerAsk(ctx, &c, k, "GET", "/users/settings", nil, &me)
	case "simkl":
		err = a.trackerAsk(ctx, &c, k, "POST", "/users/settings", nil, &me)
	case "mdblist":
		err = a.trackerAsk(ctx, &c, k, "GET", "/user", nil, &me)
	case "anilist":
		var who struct{ Viewer struct{ Name string } }
		err = a.askAniList(ctx, &c, "{Viewer{name}}", object{}, &who)
		me.Name = who.Viewer.Name
	}
	if errors.Is(err, statusError(401)) || errors.Is(err, statusError(403)) || kind == "anilist" && errors.Is(err, statusError(400)) {
		return nil, userError(c.Name + " doesn't accept that sign-in. Start again")
	}
	var odd *json.UnmarshalTypeError
	if err != nil && !errors.As(err, &odd) { // without a name it still works
		return nil, err
	}
	c.UserID = short(cmp.Or(me.User.Username, me.User.Name, me.Username, me.Name, c.Name), 60)
	return a.save(ctx, u, c, c.UserID)
}
