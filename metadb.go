package main

// MetaDB keeps what someone has watched, their stars and their watchlist, whichever server it was on. Mizly tells it, and reads nothing from it.
// It goes by the seasons of TMDB. shortcut: a show that a server numbers another way, as with some anime, can land on another episode; MetaDB's own Watchlink sorts that out.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

var metaDB = "https://metadb.net" // a variable only so that tests can stand in for it

const (
	mostEpisodes = 2000 // that it takes at once
	countsFrom   = .9   // how much of a title someone has to see, as with Plex and Jellyfin
)

var metaWaits = []time.Duration{0, 5 * time.Second, 30 * time.Second} // before each try

func (c *Connection) meta(ctx context.Context, method, path string, body, out any) error {
	return fetch(ctx, anywhere, method, c.URL+"/api/v1/"+path, http.Header{"Authorization": {"Bearer " + c.Token}, "User-Agent": {"Mizly"}}, body, out)
}

var metaIDs = []struct {
	from, to string
	good     *regexp.Regexp
}{{"tmdb:", "", regexp.MustCompile(`^\d{1,9}$`)}, {"tvdb:", "tvdb-", regexp.MustCompile(`^\d{1,9}$`)}, {"imdb:", "imdb-", regexp.MustCompile(`^tt\d{1,10}$`)}}

// metaID is what MetaDB calls a title that has these ids elsewhere, or "".
func metaID(ids []string) string {
	for _, k := range metaIDs {
		for _, id := range ids {
			if rest, ok := strings.CutPrefix(id, k.from); ok && k.good.MatchString(rest) {
				return k.to + rest
			}
		}
	}
	return ""
}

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

// tellMetaDB takes the words of Adapter.Mark. The same title on several servers is told once.
func (c *Connection) tellMetaDB(ctx context.Context, what string, stars float64, all ...watchedOn) error {
	type title struct{ kind, id string }
	type episode struct{ season, episode int }
	found, shows, order := map[title][]episode{}, map[watchedOn]*Item{}, []title{}
	add := func(kind string, ids []string, more ...episode) {
		t := title{kind, metaID(ids)}
		if t.id == "" {
			return
		}
		if _, ok := found[t]; !ok {
			order = append(order, t)
		}
		for _, e := range more {
			if e.season > 0 && e.episode > 0 && !slices.Contains(found[t], e) { // specials don't count there
				found[t] = append(found[t], e)
			}
		}
		if found[t] == nil {
			found[t] = []episode{}
		}
	}
	plays := what == "watched" || what == "unwatched"
	var problems []error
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
			add("tv", i.IDs, eps...)
		case "episode":
			var e episode
			if n, _ := fmt.Sscanf(i.Code, "S%d E%d", &e.season, &e.episode); n != 2 || !plays {
				continue // MetaDB has no stars for a single episode
			}
			at := watchedOn{one.on, i.Poster} // an episode has its show's poster
			if shows[at] == nil {
				if shows[at], err = one.item(ctx, i.Poster); err != nil {
					problems = append(problems, err)
					continue
				}
			}
			add("tv", shows[at].IDs, e)
		}
	}
	for _, t := range order {
		path := t.kind + "/" + t.id
		switch {
		case what == "save":
			problems = append(problems, c.tryMeta(ctx, "PUT", "me/watchlist/"+path, nil))
		case what == "unsave":
			problems = append(problems, c.tryMeta(ctx, "DELETE", "me/watchlist/"+path, nil))
		case what == "rate" && stars > 0:
			problems = append(problems, c.tryMeta(ctx, "PUT", path+"/rating", object{"score": stars * 2}))
		case what == "rate":
			problems = append(problems, c.tryMeta(ctx, "DELETE", path+"/rating", nil))
		case plays:
			method := map[string]string{"watched": "PUT", "unwatched": "DELETE"}[what]
			if t.kind == "movie" {
				problems = append(problems, c.tryMeta(ctx, method, "me/watched/"+path, nil))
			}
			for some := range slices.Chunk(found[t], mostEpisodes) {
				eps := []object{}
				for _, e := range some {
					eps = append(eps, object{"season": e.season, "episode": e.episode})
				}
				problems = append(problems, c.episodes(ctx, method, "me/watched/"+path, eps))
			}
		}
	}
	return errors.Join(problems...)
}

// episodes halves a list that MetaDB refuses, so one episode it doesn't know leaves the others.
func (c *Connection) episodes(ctx context.Context, method, path string, eps []object) error {
	err := c.tryMeta(ctx, method, path, object{"episodes": eps})
	if n := len(eps) / 2; n > 0 && (errors.Is(err, statusError(400)) || errors.Is(err, statusError(404)) || errors.Is(err, statusError(422))) {
		return errors.Join(c.episodes(ctx, method, path, eps[:n]), c.episodes(ctx, method, path, eps[n:]))
	}
	return err
}

// tryMeta tries again when MetaDB is out of reach or busy. shortcut: after that it's lost, unless it was a download; keep a list if people miss it.
func (c *Connection) tryMeta(ctx context.Context, method, path string, body any) (err error) {
	for _, wait := range metaWaits {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		err = c.meta(ctx, method, path, body, nil)
		var status statusError
		if err == nil || errors.As(err, &status) && status < 500 && status != 429 {
			break
		}
	}
	if method == "DELETE" && errors.Is(err, statusError(404)) { // it wasn't there
		return nil
	}
	return err
}

// tell does it on the side, so nobody waits for it.
func (c *Connection) tell(what string, stars float64, all ...watchedOn) {
	if c == nil || len(all) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := c.tellMetaDB(ctx, what, stars, all...); err != nil {
			log.Print("MetaDB didn't take it: ", explain(err))
		}
	}()
}

// track tells MetaDB once, when nearly all of a title has been seen.
func (p *Play) track(at Place) {
	if p.metadb == nil || at.Length <= 0 || at.At < at.Length*countsFrom {
		return
	}
	p.counting.Do(func() { p.metadb.tell("watched", 0, watchedOn{p.on, p.item}) })
}

// ---------- connecting

// startMetaDB asks for a short code that the person allows on MetaDB, so nobody has to type a key on a TV.
func (a *App) startMetaDB(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var got struct {
		Code   string `json:"user_code"`
		URL    string `json:"verification_uri"`
		Secret string `json:"device_code"`
	}
	err := fetch(r.Context(), anywhere, "POST", metaDB+"/api/connect", http.Header{"User-Agent": {"Mizly"}}, object{"app": "mizly"}, &got)
	if err != nil || !isHTTP(got.URL) || got.Code == "" || got.Secret == "" {
		return nil, userError("MetaDB gave no code. Use a key instead")
	}
	key := rand.Text()
	a.keepCode(key, &quickCode{user: u.ID, secret: got.Secret, made: time.Now()})
	return object{"key": key, "code": got.Code, "url": got.URL}, nil
}

func (a *App) checkMetaDB(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	key := r.PathValue("key")
	a.mu.Lock()
	q := a.quick[key]
	a.mu.Unlock()
	if q == nil || q.user != u.ID || q.c.URL != "" {
		return nil, userError("That code is too old. Start again")
	}
	var got struct {
		Key string `json:"api_key"`
	}
	if err := fetch(r.Context(), anywhere, "POST", metaDB+"/api/connect/token", http.Header{"User-Agent": {"Mizly"}}, object{"device_code": q.secret}, &got); err != nil || got.Key == "" {
		return object{"approved": false}, nil // not yet
	}
	a.mu.Lock()
	delete(a.quick, key) // it works once
	a.mu.Unlock()
	return a.keepMetaDB(r.Context(), u, got.Key)
}

func (a *App) connectMetaDB(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	return a.keepMetaDB(r.Context(), u, strings.TrimSpace(d.Key))
}

func (a *App) keepMetaDB(ctx context.Context, u *User, key string) (any, error) {
	if key == "" || len(key) > 500 || !oneLine(key) {
		return nil, userError("That isn't a MetaDB key")
	}
	c := Connection{Type: "metadb", Name: "MetaDB", URL: metaDB, Token: key}
	who, err := c.metaName(ctx)
	if err != nil {
		return nil, err
	}
	c.UserID = who
	return a.save(ctx, u, c, who)
}

func (c *Connection) metaName(ctx context.Context) (string, error) {
	var me struct{ Username string }
	err := c.meta(ctx, "GET", "me", nil, &me)
	if errors.Is(err, statusError(401)) || errors.Is(err, statusError(403)) {
		return "", userError("MetaDB doesn't accept that key. Make a new one there under Settings, Imports and apps")
	}
	return me.Username, err
}

// aboutMetaDB is for the settings page: who is connected, and whether it still works.
func (a *App) aboutMetaDB(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	if u.metadb == nil {
		return object{}, nil
	}
	out := object{"id": u.metadb.ID, "name": u.metadb.UserID}
	if _, err := u.metadb.metaName(r.Context()); err != nil {
		out["error"] = explain(err)
	}
	return out, nil
}
