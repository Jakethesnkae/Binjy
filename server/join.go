package main

// AniList has no codes for devices: it only sends people back to one web page with their sign-in. So that page is here, on app.mizly.org
// or a Mizly of your own, and hands the sign-in to the device that showed the code. It is kept in memory until then, ten minutes at most, and given once.

import (
	"crypto/rand"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const joinLasts, mostJoins = 10 * time.Minute, 2000

type join struct {
	secret string // only the device has it
	key    trackerKey
	made   time.Time
}

type joins struct {
	mu sync.Mutex
	by map[string]*join // by the code that people see
}

func (j *joins) start(site string) (deviceCode, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for code, one := range j.by {
		if time.Since(one.made) > joinLasts {
			delete(j.by, code)
		}
	}
	if len(j.by) >= mostJoins {
		return deviceCode{}, userError("Too many people are connecting right now. Try again in a few minutes")
	}
	if j.by == nil {
		j.by = map[string]*join{}
	}
	text, secret := rand.Text(), rand.Text()
	code := text[:4] + "-" + text[4:8]
	j.by[code] = &join{secret: secret, made: time.Now()}
	return deviceCode{Secret: secret, Code: code, Page: site + "/join", WithCode: site + "/join/" + code}, nil
}

func (j *joins) give(code string, k trackerKey) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	one := j.by[code]
	if one == nil || time.Since(one.made) > joinLasts || one.key.Access != "" {
		return false
	}
	one.key = k
	return true
}

// take gives the sign-in once, or an empty one while nobody has allowed it.
func (j *joins) take(secret string) (trackerKey, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for code, one := range j.by {
		if one.secret == secret && time.Since(one.made) <= joinLasts {
			if one.key.Access != "" {
				delete(j.by, code)
			}
			return one.key, nil
		}
	}
	return trackerKey{}, statusError(404)
}

var aniListKey = regexp.MustCompile(`^[\w.-]{20,}$`)

func (a *App) joinRoutes(mux *http.ServeMux) {
	page := func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, webFiles, "web/join.html") }
	for _, at := range []string{"GET /join", "GET /join/{code}", "GET /connected"} {
		mux.HandleFunc(at, page)
	}
	mux.Handle("GET /api/join", handler(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return object{"id": a.serviceIDs(r.Context())["anilist"]}, nil
	}))
	mux.Handle("POST /api/join", handler(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.joins.start("https://" + r.Host)
	}))
	mux.Handle("POST /api/join/token", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d struct{ Secret string }
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.joins.take(d.Secret)
	}))
	mux.Handle("POST /api/join/{code}", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d struct {
			Token string
			Lasts float64
		}
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		if len(d.Token) > 4000 || !aniListKey.MatchString(d.Token) {
			return nil, userError("AniList gave no sign-in. Start again")
		}
		if !a.joins.give(strings.ToUpper(r.PathValue("code")), trackerKey{Access: d.Token, Lasts: d.Lasts}) {
			return nil, userError("That code is too old. Start again in Mizly")
		}
		return object{}, nil
	}))
}
