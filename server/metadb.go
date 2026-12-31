package main

// MetaDB keeps what someone has watched, their stars and their watchlist, whichever server it was on. Mizly tells it, and reads nothing from it.
// It goes by the seasons of TMDB. shortcut: a show that a server numbers another way, as with some anime, can land on another episode; MetaDB's own Watchlink sorts that out.

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

var metaDB = "https://metadb.net" // a variable only so that tests can stand in for it

const mostEpisodes = 2000 // that it takes at once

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

// tellMetaDB passes on what happened with these titles.
func (c *Connection) tellMetaDB(ctx context.Context, what string, stars float64, all []seenTitle) error {
	var problems []error
	for _, t := range all {
		id := metaID(t.ids)
		if id == "" {
			continue
		}
		path := map[string]string{"movie": "movie/", "show": "tv/"}[t.kind] + id
		switch {
		case what == "save":
			problems = append(problems, c.tryMeta(ctx, "PUT", "me/watchlist/"+path, nil))
		case what == "unsave":
			problems = append(problems, c.tryMeta(ctx, "DELETE", "me/watchlist/"+path, nil))
		case what == "rate" && stars > 0:
			problems = append(problems, c.tryMeta(ctx, "PUT", path+"/rating", object{"score": stars * 2}))
		case what == "rate":
			problems = append(problems, c.tryMeta(ctx, "DELETE", path+"/rating", nil))
		default:
			method := map[string]string{"watched": "PUT", "unwatched": "DELETE"}[what]
			if t.kind == "movie" {
				problems = append(problems, c.tryMeta(ctx, method, "me/watched/"+path, nil))
			}
			for some := range slices.Chunk(t.eps, mostEpisodes) {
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

func (c *Connection) tryMeta(ctx context.Context, method, path string, body any) error {
	err := again(ctx, func() error { return c.meta(ctx, method, path, body, nil) })
	if method == "DELETE" && errors.Is(err, statusError(404)) { // it wasn't there
		return nil
	}
	return err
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
	c := u.trackers.of("metadb")
	if c == nil {
		return object{}, nil
	}
	out := object{"id": c.ID, "name": c.UserID}
	if _, err := c.metaName(r.Context()); err != nil {
		out["error"] = explain(err)
	}
	return out, nil
}
