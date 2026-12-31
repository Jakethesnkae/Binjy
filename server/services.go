package main

// Trakt and the like want to know which app is asking. Those ids, and the secret that Trakt wants with them, are set by the owner of app.mizly.org under Admin.
// Apps ask there, so nothing secret is inside an app. A Mizly of your own uses its own.

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var doorAt = "https://app.mizly.org" // a variable only so that tests can stand in for it

type serviceKey struct{ ID, Secret string }

// keys are asked for again after a while, so a change under Admin arrives.
type keys struct {
	mu   sync.Mutex
	ids  map[string]string
	when time.Time
	busy map[string]*counted
}

type counted struct {
	n     int
	since time.Time
}

// ownKeys are the ones this Mizly has, if it's on a server.
func (a *App) ownKeys(ctx context.Context) (map[string]serviceKey, error) {
	var out struct{ Data map[string]serviceKey }
	return out.Data, a.ask(ctx, "GET", "services", "", nil, &out)
}

func (a *App) serviceIDs(ctx context.Context) map[string]string {
	k := &a.keys
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.ids != nil && time.Since(k.when) < 10*time.Minute {
		return k.ids
	}
	ids := map[string]string{}
	var err error
	if a.local != nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err = fetch(ctx, anywhere, "GET", doorAt+"/api/services", nil, nil, &ids)
	} else {
		var own map[string]serviceKey
		own, err = a.ownKeys(ctx)
		for name, one := range own {
			ids[name] = one.ID
		}
	}
	if err != nil && k.ids != nil { // better the ones from before
		ids = k.ids
	}
	k.ids, k.when = ids, time.Now()
	if err != nil {
		k.when = k.when.Add(-9 * time.Minute) // and again soon
	}
	return ids
}

func (a *App) serviceRoutes(mux *http.ServeMux) {
	if a.local != nil {
		return
	}
	mux.Handle("GET /api/services", handler(func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.serviceIDs(r.Context()), nil }))
	mux.Handle("POST /api/services/trakt/token", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		if !a.keys.may(a.clientIP(r)) {
			return nil, userError("Too many tries. Wait a moment")
		}
		var d struct{ Code, Again string }
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		k, err := a.traktToken(r.Context(), d.Code, d.Again)
		if err != nil {
			return object{}, nil // not yet, or not anymore
		}
		return k, nil
	}))
}

// may counts, because anyone can knock there. A device asks every five seconds while someone signs in.
func (k *keys) may(ip string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for who, c := range k.busy {
		if time.Since(c.since) > time.Minute {
			delete(k.busy, who)
		}
	}
	if k.busy == nil {
		k.busy = map[string]*counted{}
	}
	c := k.busy[ip]
	if c == nil {
		if len(k.busy) >= 10000 {
			return false
		}
		c = &counted{since: time.Now()}
		k.busy[ip] = c
	}
	c.n++
	return c.n <= 60
}

// traktToken is the one step that needs the secret, so apps have app.mizly.org do it. It keeps nothing of it.
func (a *App) traktToken(ctx context.Context, code, again string) (k trackerKey, err error) {
	if a.local != nil {
		err = fetch(ctx, anywhere, "POST", doorAt+"/api/services/trakt/token", nil, object{"code": code, "again": again}, &k)
		if err == nil && k.Access == "" {
			err = statusError(401)
		}
		return k, err
	}
	own, err := a.ownKeys(ctx)
	if err != nil {
		return k, err
	}
	me := own["trakt"]
	if code != "" {
		return k, fetchInto(ctx, traktAPI+"/oauth/device/token", object{"code": code, "client_id": me.ID, "client_secret": me.Secret}, &k)
	}
	return k, fetchInto(ctx, traktAPI+"/oauth/token", object{"refresh_token": again, "client_id": me.ID, "client_secret": me.Secret, "redirect_uri": "urn:ietf:wg:oauth:2.0:oob", "grant_type": "refresh_token"}, &k)
}

func fetchInto(ctx context.Context, address string, body object, k *trackerKey) error {
	return fetch(ctx, anywhere, "POST", address, http.Header{"User-Agent": {"Mizly/1.0"}}, body, k)
}

// trackerToken gets a sign-in for a code, or a new one for an old one.
func (a *App) trackerToken(ctx context.Context, kind string, with url.Values) (k trackerKey, err error) {
	if kind == "trakt" {
		return a.traktToken(ctx, with.Get("device_code"), with.Get("refresh_token"))
	}
	with.Set("client_id", a.serviceIDs(ctx)[kind])
	err = postForm(ctx, trackerAt(kind)+map[string]string{"simkl": "/oauth2/token", "mdblist": "/oauth/token/"}[kind], with, &k)
	return k, err
}

func postForm(ctx context.Context, address string, with url.Values, out any) error {
	return fetch(ctx, anywhere, "POST", address, http.Header{"User-Agent": {"Mizly/1.0"}}, form(with), out)
}

// form is a body that isn't JSON.
type form url.Values
