package main

// Asking for movies and shows that nobody has yet, through a person's own sign-in to Seerr (before: Overseerr and Jellyseerr).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const seerrCookie = "connect.sid"

var errNoSeerr = userError("Connect Seerr under Settings first")

// Wish is a title on Seerr. State is "" when it can be asked for.
type Wish struct {
	ID       int          `json:"id"` // what TMDB calls it
	Kind     string       `json:"kind"`
	Title    string       `json:"title"`
	Year     string       `json:"year"`
	Poster   string       `json:"poster"`
	Wide     string       `json:"wide,omitempty"`
	Overview string       `json:"overview,omitempty"`
	State    string       `json:"state"` // "waiting" for approval, "coming", "partly" or "here"; for a request also "declined" or "failed"
	Seasons  []WishSeason `json:"seasons,omitempty"`
}

type WishSeason struct {
	Number   int    `json:"number"`
	Episodes int    `json:"episodes"`
	State    string `json:"state"`
}

type seerrMedia struct {
	Status  int
	Seasons []struct{ SeasonNumber, Status int }
	// Requests still waiting count too: Seerr only marks a season once it's approved.
	Requests []struct {
		Status  int
		Is4k    bool
		Seasons []struct{ SeasonNumber, Status int }
	}
}

// seerrTitle is a movie or a show, from a list or by itself.
type seerrTitle struct {
	ID                                                int
	MediaType, Title, Name, ReleaseDate, FirstAirDate string
	PosterPath, BackdropPath, Overview                string
	MediaInfo                                         *seerrMedia
	Seasons                                           []struct{ SeasonNumber, EpisodeCount int }
}

// What Seerr calls how far a title is, and a request.
var (
	mediaStates   = map[int]string{2: "waiting", 3: "coming", 4: "partly", 5: "here"}
	requestStates = map[int]string{1: "waiting", 2: "coming", 3: "declined", 4: "failed", 5: "here"}
)

var tmdbPicture = regexp.MustCompile(`^/[\w-]+\.(jpg|png)$`)

// fromTMDB is where a picture is. Those are public, so they say nothing about anyone's server.
func fromTMDB(path, size string) string {
	if !tmdbPicture.MatchString(path) {
		return ""
	}
	return "https://image.tmdb.org/t/p/" + size + path
}

func (t seerrTitle) wish(kind string) Wish {
	w := Wish{ID: t.ID, Kind: "movie", Title: cmp.Or(t.Title, t.Name, "Unknown"), Overview: t.Overview, Poster: fromTMDB(t.PosterPath, "w342"), Wide: fromTMDB(t.BackdropPath, "w1280")}
	if kind == "tv" {
		w.Kind = "show"
	}
	w.Year, _, _ = strings.Cut(cmp.Or(t.ReleaseDate, t.FirstAirDate), "-")
	seasons := map[int]string{}
	if m := t.MediaInfo; m != nil {
		w.State = mediaStates[m.Status]
		for _, r := range m.Requests {
			for _, s := range r.Seasons {
				if !r.Is4k && (r.Status == 1 || r.Status == 2) {
					seasons[s.SeasonNumber] = requestStates[r.Status]
				}
			}
		}
		for _, s := range m.Seasons {
			if state := mediaStates[s.Status]; state != "" {
				seasons[s.SeasonNumber] = state
			}
		}
	}
	for _, s := range t.Seasons {
		if s.SeasonNumber > 0 && s.EpisodeCount > 0 {
			w.Seasons = append(w.Seasons, WishSeason{s.SeasonNumber, s.EpisodeCount, seasons[s.SeasonNumber]})
		}
	}
	return w
}

// ---------- talking to it

// seerr is one person's Seerr, for one visit: what it wants remembered between two calls lives in the jar.
type seerr struct {
	c   *Connection
	jar *cookiejar.Jar
	at  *url.URL
}

func seerrAt(c *Connection) (*seerr, error) {
	at, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	if c.Token != "" {
		jar.SetCookies(at, []*http.Cookie{{Name: seerrCookie, Value: c.Token, Path: "/"}})
	}
	return &seerr{c, jar, at}, nil
}

func (s *seerr) cookie(name string) string {
	for _, c := range s.jar.Cookies(s.at) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// seerrRefusal is a refusal in Seerr's own words, such as that someone used up their requests.
type seerrRefusal struct {
	statusError
	said string
}

func (e seerrRefusal) Unwrap() error { return e.statusError }

func (s *seerr) call(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	h := http.Header{}
	if method == "POST" { // where its owner turned on protection against other sites, it wants this back. It gave it with the call before
		if key := s.cookie("XSRF-TOKEN"); key != "" {
			key, _ = url.QueryUnescape(key)
			h.Set("X-Xsrf-Token", key)
		}
	}
	client := *s.c.client()
	client.Jar = s.jar
	res, err := send(ctx, &client, method, s.c.URL+"/api/v1/"+path, h, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 || res.StatusCode == 202 { // 202 is how it says that there was nothing to do
		var said struct{ Message, Error string }
		_ = json.NewDecoder(http.MaxBytesReader(nil, res.Body, 100000)).Decode(&said) // without words the number has to do
		return seerrRefusal{statusError(res.StatusCode), cmp.Or(said.Message, said.Error)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(limited(res.Body)).Decode(out)
}

// seerrProblem puts what went wrong in words. Seerr answers 403 both to someone it doesn't know and to someone who may not do this.
func seerrProblem(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	var no seerrRefusal
	if errors.As(err, &no) {
		switch {
		case no.statusError == 401, no.statusError == 403 && strings.Contains(no.said, "access this endpoint"):
			return userError("Your sign-in to Seerr has run out. Connect it again under Settings, Requests")
		case no.said != "" && no.statusError < 500:
			return userError("Seerr says: " + strings.TrimRight(short(no.said, 200), "."))
		}
	}
	return userError("Seerr: " + explain(err))
}

// ---------- connecting

// connectSeerr finds Seerr at an address and says how people sign in there, or signs in when that is given too.
func (a *App) connectSeerr(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Address, Way, Username, Password, Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	tries, err := addresses(d.Address)
	if err != nil {
		return nil, userError("Enter an address like 192.168.1.20:5055 or https://requests.example.com")
	}
	type about struct {
		ApplicationTitle             string
		Initialized                  bool
		MediaServerType              int
		LocalLogin, MediaServerLogin *bool
	}
	found, infos := make([]*seerr, len(tries)), make([]about, len(tries))
	probe, cancel := context.WithTimeout(r.Context(), answerTime)
	defer cancel()
	best, errs := first(len(tries), func(int) time.Duration { return time.Second }, func(i int) error {
		at, _ := url.Parse(tries[i])
		at.Path = "" // Seerr is always at the top of its address, and people paste the page they were on
		c := &Connection{Type: "seerr", URL: at.String(), Trusted: u.trusts(at.String()), Own: true}
		s, err := seerrAt(c)
		if err != nil {
			return err
		}
		if err = s.call(probe, "GET", "settings/public", nil, &infos[i]); err == nil && infos[i].ApplicationTitle == "" {
			err = errOther
		}
		found[i] = s
		return err
	})
	if best < 0 {
		var private userError
		if errors.As(errs[len(errs)-1], &private) {
			return nil, private
		}
		return nil, userError("No Seerr answered at that address. Check it, and that this device can reach it")
	}
	if err := openly(tries, best); err != nil {
		return nil, err
	}
	s, info := found[best], infos[best]
	if !info.Initialized {
		return nil, userError("This Seerr isn't set up yet. Finish that in a browser first")
	}
	off := func(b *bool) bool { return b != nil && !*b }
	ways := []string{}
	if kind := []string{"plex", "plex", "jellyfin", "emby"}; !off(info.MediaServerLogin) && info.MediaServerType >= 0 && info.MediaServerType < len(kind) { // Overseerr only knows Plex and doesn't say so
		ways = append(ways, kind[info.MediaServerType])
	}
	if !off(info.LocalLogin) {
		ways = append(ways, "local")
	}
	if d.Way == "" {
		return object{"address": s.c.URL, "name": short(info.ApplicationTitle, 60), "ways": ways}, nil
	}
	if !slices.Contains(ways, d.Way) {
		return nil, userError("This Seerr doesn't take that sign-in")
	}
	path, body := d.Way, object{"username": d.Username, "password": d.Password}
	switch d.Way {
	case "emby":
		path = "jellyfin" // Seerr uses one for both
	case "local":
		body = object{"email": d.Username, "password": d.Password}
	case "plex":
		pin, _, err := a.plexServers(r.Context(), u, d.Key)
		if err != nil {
			return nil, err
		}
		if pin.token == "" {
			return nil, userError("Plex didn't approve. Try again")
		}
		body = object{"authToken": pin.token}
	}
	var me struct {
		ID                                                           int
		DisplayName, Username, PlexUsername, JellyfinUsername, Email string
	}
	if err := s.call(r.Context(), "POST", "auth/"+path, body, &me); err != nil {
		var no seerrRefusal
		if errors.As(err, &no) { // it words this in many ways
			if d.Way == "plex" {
				return nil, userError("Seerr didn't let that Plex account in. Ask whoever runs it to add you")
			}
			return nil, userError("Seerr didn't accept that sign-in")
		}
		return nil, seerrProblem(err)
	}
	if s.c.Token = s.cookie(seerrCookie); s.c.Token == "" || me.ID == 0 {
		return nil, userError("Unexpected answer from Seerr")
	}
	s.c.Name, s.c.UserID = info.ApplicationTitle, strconv.Itoa(me.ID)
	return a.save(r.Context(), u, *s.c, cmp.Or(me.DisplayName, me.Username, me.PlexUsername, me.JellyfinUsername, me.Email))
}

// ---------- what the pages ask

func (a *App) withSeerr(next func(w http.ResponseWriter, r *http.Request, s *seerr) (any, error)) handler {
	return a.member(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		if u.seerr == nil {
			return nil, errNoSeerr
		}
		s, err := seerrAt(u.seerr)
		if err != nil {
			return nil, err
		}
		return next(w, r, s)
	})
}

// find gives what matches some words, or without any what many people watch now.
func (s *seerr) find(_ http.ResponseWriter, r *http.Request) (any, error) {
	path := "discover/trending?page=1"
	if q := strings.TrimSpace(short(r.URL.Query().Get("q"), 200)); q != "" {
		path = "search?page=1&query=" + strings.ReplaceAll(url.QueryEscape(q), "+", "%20") // it refuses a plus
	}
	var got struct{ Results []seerrTitle }
	if err := s.call(r.Context(), "GET", path, nil, &got); err != nil {
		return nil, seerrProblem(err)
	}
	out := []Wish{}
	for _, t := range got.Results {
		if t.MediaType == "movie" || t.MediaType == "tv" { // people and collections come along
			out = append(out, t.wish(t.MediaType))
		}
	}
	return object{"items": out}, nil
}

func seerrPath(kind string, id int) (string, error) {
	if (kind != "movie" && kind != "show") || id <= 0 {
		return "", errBadID
	}
	if kind == "show" {
		kind = "tv"
	}
	return kind + "/" + strconv.Itoa(id), nil
}

func (s *seerr) title(ctx context.Context, kind string, id int) (*Wish, error) {
	path, err := seerrPath(kind, id)
	if err != nil {
		return nil, err
	}
	var t seerrTitle
	if err := s.call(ctx, "GET", path, nil, &t); err != nil {
		return nil, seerrProblem(err)
	}
	w := t.wish(strings.Split(path, "/")[0])
	return &w, nil
}

func (s *seerr) one(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, _ := strconv.Atoi(r.URL.Query().Get("id"))
	return s.title(r.Context(), r.URL.Query().Get("kind"), id)
}

// ask makes the request, and gives the title as it is after that.
func (s *seerr) ask(w http.ResponseWriter, r *http.Request) (any, error) {
	var d struct {
		Kind    string
		ID      int
		Seasons []int
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	if _, err := seerrPath(d.Kind, d.ID); err != nil {
		return nil, err
	}
	body := object{"mediaType": "movie", "mediaId": d.ID}
	if d.Kind == "show" {
		if len(d.Seasons) == 0 || len(d.Seasons) > 200 {
			return nil, userError("Choose a season first")
		}
		body = object{"mediaType": "tv", "mediaId": d.ID, "seasons": d.Seasons}
	}
	if err := s.call(r.Context(), "GET", "auth/me", nil, nil); err != nil { // also gets what a protected one wants back
		return nil, seerrProblem(err)
	}
	if err := s.call(r.Context(), "POST", "request", body, nil); err != nil {
		return nil, seerrProblem(err)
	}
	if now, err := s.title(r.Context(), d.Kind, d.ID); err == nil {
		return now, nil
	}
	return object{}, nil // it worked, whatever happened after
}

// asked lists what this person asked for, newest first.
func (s *seerr) asked(_ http.ResponseWriter, r *http.Request) (any, error) {
	var got struct {
		Results []struct {
			Status int
			Type   string
			Media  struct{ TmdbID, Status int }
		}
	}
	const many = 20
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	if err := s.call(r.Context(), "GET", fmt.Sprintf("request?take=%d&skip=%d&sort=added&requestedBy=%s", many, max(0, start), url.QueryEscape(s.c.UserID)), nil, &got); err != nil {
		return nil, seerrProblem(err)
	}
	all := make([]*Wish, len(got.Results))
	var wait sync.WaitGroup
	for i, one := range got.Results {
		kind := map[string]string{"movie": "movie", "tv": "show"}[one.Type]
		wait.Go(func() { // a request only has a number, no name
			w, err := s.title(r.Context(), kind, one.Media.TmdbID)
			if err != nil {
				return
			}
			w.Overview, w.Seasons, w.State = "", nil, requestStates[one.Status]
			if state := mediaStates[one.Media.Status]; one.Status == 2 && (state == "partly" || state == "here") {
				w.State = state
			}
			all[i] = w
		})
	}
	wait.Wait()
	return object{"items": slices.DeleteFunc(all, func(w *Wish) bool { return w == nil }), "more": len(got.Results) == many}, nil
}

func (a *App) seerrRoutes(mux *http.ServeMux) {
	if runtime.GOOS == "js" { // inside a TV's page, which may not see the cookie that Seerr signs people in with
		return
	}
	mux.Handle("GET /api/seerr", a.member(func(_ http.ResponseWriter, _ *http.Request, u *User) (any, error) {
		if u.seerr == nil {
			return object{}, nil
		}
		return object{"id": u.seerr.ID, "name": u.seerr.Name}, nil
	}))
	mux.Handle("POST /api/seerr", a.member(a.connectSeerr))
	for path, do := range map[string]func(*seerr, http.ResponseWriter, *http.Request) (any, error){
		"GET /api/seerr/find": (*seerr).find, "GET /api/seerr/title": (*seerr).one, "POST /api/seerr/ask": (*seerr).ask, "GET /api/seerr/asked": (*seerr).asked} {
		mux.Handle(path, a.withSeerr(func(w http.ResponseWriter, r *http.Request, s *seerr) (any, error) { return do(s, w, r) }))
	}
}
