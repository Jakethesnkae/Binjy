package main

// Trakt and the like want to know which app is asking. Those ids aren't secret. The owner of app.mizly.org sets them under Admin, and apps ask there.
// A Mizly of your own uses its own.

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var doorAt = "https://app.mizly.org" // a variable only so that tests can stand in for it

// keys are asked for again after a while, so a change under Admin arrives.
type keys struct {
	mu   sync.Mutex
	ids  map[string]string
	when time.Time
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
		var own struct {
			Data map[string]struct{ ID string }
		}
		err = a.ask(ctx, "GET", "services", "", nil, &own)
		for name, one := range own.Data {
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
	if a.local == nil {
		mux.Handle("GET /api/services", handler(func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.serviceIDs(r.Context()), nil }))
		a.joinRoutes(mux)
	}
}

// trackerToken gets a sign-in for a code, or a new one for an old one.
func (a *App) trackerToken(ctx context.Context, kind string, with url.Values) (k trackerKey, err error) {
	if kind == "anilist" {
		if a.local == nil {
			return a.joins.take(with.Get("device_code"))
		}
		err = fetch(ctx, anywhere, "POST", doorAt+"/api/join/token", nil, object{"secret": with.Get("device_code")}, &k)
		return k, err
	}
	id := a.serviceIDs(ctx)[kind]
	if kind == "trakt" { // the same steps, in its own words
		if code := with.Get("device_code"); code != "" {
			err = traktPost(ctx, "/oauth/device/token", object{"code": code, "client_id": id}, &k)
			return k, err
		}
		err = traktPost(ctx, "/oauth/token", object{"refresh_token": with.Get("refresh_token"), "client_id": id, "redirect_uri": "https://app.mizly.org/connected", "grant_type": "refresh_token"}, &k)
		return k, err
	}
	with.Set("client_id", id)
	err = postForm(ctx, trackerAt(kind)+map[string]string{"simkl": "/oauth2/token", "mdblist": "/oauth/token/"}[kind], with, &k)
	return k, err
}

func traktPost(ctx context.Context, path string, body object, out any) error {
	return fetch(ctx, anywhere, "POST", traktDoor+path, http.Header{"User-Agent": {"Mizly/1.0"}}, body, out)
}

func postForm(ctx context.Context, address string, with url.Values, out any) error {
	return fetch(ctx, anywhere, "POST", address, http.Header{"User-Agent": {"Mizly/1.0"}}, form(with), out)
}

// form is a body that isn't JSON.
type form url.Values
