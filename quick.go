package main

// Quick Connect: Jellyfin shows a short code here, and someone who is signed in on another screen types it there. No password on a TV.

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"time"
)

type quickCode struct {
	user, secret, who string
	c                 Connection
	made              time.Time
}

func (a *App) startQuick(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Address, Home string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	c, err := a.reachEmby(r.Context(), u, "jellyfin", d.Address, d.Home)
	if err != nil {
		return nil, err
	}
	who := newDevice()
	var got struct{ Secret, Code string }
	for _, method := range []string{"POST", "GET"} { // Jellyfin before 10.9 wants the second
		if err = fetch(r.Context(), c.client(), method, c.URL+"/QuickConnect/Initiate", embyDevice(who), nil, &got); !errors.Is(err, statusError(405)) && !errors.Is(err, statusError(404)) {
			break
		}
	}
	if err != nil || got.Secret == "" || got.Code == "" {
		return nil, userError(c.Name + " has Quick Connect turned off. Sign in with a username and password, or have its owner turn it on")
	}
	key := rand.Text()
	a.keepCode(key, &quickCode{u.ID, got.Secret, who, c, time.Now()})
	return object{"key": key, "code": got.Code, "name": c.Name}, nil
}

func (a *App) keepCode(key string, code *quickCode) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, q := range a.quick {
		if time.Since(q.made) > 15*time.Minute {
			delete(a.quick, k)
		}
	}
	if a.quick == nil {
		a.quick = map[string]*quickCode{}
	}
	thin(a.quick, mostRooms, func(q *quickCode) (string, time.Time) { return q.user, q.made }, code.user)
	a.quick[key] = code
}

func (a *App) checkQuick(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	key := r.PathValue("key")
	a.mu.Lock()
	q := a.quick[key]
	a.mu.Unlock()
	if q == nil || q.user != u.ID || q.c.URL == "" {
		return nil, userError("That code is too old. Start again")
	}
	var is struct{ Authenticated bool }
	err := fetch(r.Context(), q.c.client(), "GET", q.c.URL+"/QuickConnect/Connect?"+url.Values{"secret": {q.secret}}.Encode(), embyDevice(q.who), nil, &is)
	if errors.Is(err, statusError(404)) || errors.Is(err, statusError(400)) {
		return nil, userError("That code is too old. Start again")
	}
	if err != nil || !is.Authenticated {
		return object{"approved": false}, nil // it may only be slow
	}
	a.mu.Lock()
	delete(a.quick, key) // it works once
	a.mu.Unlock()
	return a.enterEmby(r.Context(), u, q.c, q.who, "/Users/AuthenticateWithQuickConnect", object{"Secret": q.secret})
}

// enterEmby signs in one way or the other, and keeps the server.
func (a *App) enterEmby(ctx context.Context, u *User, c Connection, who, path string, body object) (any, error) {
	var in struct {
		AccessToken string
		User        struct {
			ID   string `json:"Id"`
			Name string
		}
	}
	err := fetch(ctx, c.client(), "POST", c.URL+path, embyDevice(who), body, &in)
	if errors.Is(err, statusError(400)) || errors.Is(err, statusError(401)) || errors.Is(err, statusError(403)) {
		if path == "/Users/AuthenticateByName" {
			return nil, userError(c.Name + " didn't accept that username and password")
		}
		return nil, userError(c.Name + " didn't accept that code. Start again")
	}
	if err != nil {
		return nil, err
	}
	if !validID.MatchString(in.User.ID) || in.AccessToken == "" || !oneLine(in.AccessToken) {
		return nil, userError("Unexpected answer from the server")
	}
	c.Token, c.UserID = in.AccessToken, in.User.ID
	return a.save(ctx, u, c, in.User.Name)
}
