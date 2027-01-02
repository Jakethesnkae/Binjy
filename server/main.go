// Mizly: browse, play and watch together across Plex, Jellyfin, Emby and Silo.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ui.js is named so that building without the compiled interface fails here, not in the browser.
//
//go:embed web web/ui.js
var webFiles embed.FS

const csp = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; media-src 'self' blob: https: http:; connect-src 'self' https: http: wss://*.openwatch.party; worker-src 'self' blob:; " + // video may come straight from the media server
	"img-src 'self' data: blob: https: http:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// User comes from the sign-in service, with the servers this person may use.
type User struct {
	ID          string       `json:"id"`
	Role        string       `json:"role"`
	Connections []Connection `json:"connections"`
	OwnerURLs   []string     `json:"ownerUrls"`
	Kids        int          `json:"kids"` // up to which age, in a child's profile
	plex        *Connection  // their Plex account itself, or nil
	all         sources
	seerr       *Connection   // where they ask for what's missing, or nil
	arrs        []*Connection // their Sonarr and Radarr
	trackers    *trackers     // where they keep what they've seen
}

var (
	errSignIn = errors.New("sign in")
	errAdmin  = errors.New("admins only")
)

// version is the commit this was built from. install.sh fills it in.
var version string

type App struct {
	hub        *Hub
	auth       *url.URL // the sign-in service, reachable only from this machine
	key        string   // proves to it that a request comes from here
	trustProxy bool
	mu         sync.Mutex
	pins       map[string]*plexPin
	quick      map[string]*quickCode
	tokens     tokens // of the trackers
	telling    telling
	keys       keys // for them, on a server of your own
	joins      joins
	anime      animeList
	visitors   visitors
	local      *local    // inside an app: instead of the sign-in service
	casts      *casts    // inside an app: the TVs at home
	shelf      *shelf    // inside an app: what's downloaded
	pages      *newPages // inside an app: newer pages than its own. Elsewhere: a copy of them for the apps
}

// ---------- signing in

// ask calls the sign-in service's own routes, which the outside can't reach.
func (a *App) ask(ctx context.Context, method, path, cookie string, body, out any) error {
	if a.local != nil {
		return a.local.ask(method, path, cookie, body, out)
	}
	h := http.Header{"X-Internal-Key": {a.key}}
	if cookie != "" {
		h.Set("Cookie", cookie)
	}
	return fetch(ctx, anywhere, method, a.auth.String()+"/internal/"+path, h, body, out)
}

func (a *App) user(r *http.Request) (*User, error) {
	cookie := strings.Join(r.Header["Cookie"], "; ")
	if cookie == "" {
		return nil, errSignIn
	}
	return a.visitors.find(r.Context(), cookie, func(ctx context.Context) (*User, error) {
		var u *User
		if err := a.ask(ctx, "GET", "session", cookie, nil, &u); err != nil {
			return nil, err
		}
		if u == nil {
			return nil, errSignIn
		}
		u.trackers = &trackers{app: a}
		for _, c := range u.Connections {
			c.user = u.ID
			switch c.Type { // these have nothing to watch
			case "seerr":
				if c.Own {
					u.seerr = &c
				}
			case "metadb", "trakt", "simkl", "mdblist", "anilist":
				if c.Own {
					u.trackers.all = append(u.trackers.all, &c)
				}
			case "plexaccount":
				if c.Own {
					u.plex = &c
				}
			case "sonarr", "radarr":
				if c.Own {
					u.arrs = append(u.arrs, &c)
				}
			default:
				u.all = append(u.all, adapterFor(c))
			}
		}
		for _, on := range u.all {
			on.Conn().account = u.plex
		}
		if u.Kids > 0 {
			u.seerr, u.arrs, u.trackers = nil, nil, nil
			for i, on := range u.all {
				u.all[i] = &forKids{on, u.Kids}
			}
		}
		return u, nil
	})
}

// clientIP feeds Better Auth's rate limits, so it must not come from a header the caller controls.
func (a *App) clientIP(r *http.Request) string {
	if a.trustProxy {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if ip := strings.TrimSpace(hops[len(hops)-1]); net.ParseIP(ip) != nil {
			return ip
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (a *App) authProxy() http.Handler {
	return &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(a.auth)
		p.Out.Header.Set("X-Client-Ip", a.clientIP(p.In))
		p.Out.Header.Set("X-Site-Host", p.In.Host)
	}, ModifyResponse: func(r *http.Response) error {
		r.Header.Set("Cache-Control", "no-store")
		if r.Request.Method != "GET" { // such as signing out, or a new password
			a.visitors.leave(strings.Join(r.Request.Header["Cookie"], "; "))
		}
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Print("sign-in service: ", err)
		reply(w, 502, object{"message": "The sign-in service isn't answering. Try again in a moment."})
	}}
}

// ---------- replies

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// packs says whether big answers are made smaller on their way. Inside an app they don't go anywhere.
var packs bool

// answer is reply for a page, whose browser says whether it can unpack.
func answer(w http.ResponseWriter, r *http.Request, body any) {
	raw, err := json.Marshal(body)
	if err != nil || !packs || len(raw) < 1400 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") { // less fits in one packet anyway
		reply(w, 200, body)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Encoding", "gzip")
	h.Set("Vary", "Accept-Encoding")
	z := packers.Get().(*gzip.Writer)
	z.Reset(w)
	z.Write(raw)
	z.Close()
	packers.Put(z)
}

// packers are used again, because a new one takes more than a megabyte.
var packers = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return z }}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// ServeHTTP sends the returned value as JSON, or the error in words. A nil value means the handler already replied.
func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := h(w, r)
	var user userError
	switch {
	case err == nil:
		if body != nil {
			answer(w, r, body)
		}
	case errors.Is(err, errSignIn):
		reply(w, 401, object{"error": "Sign in first"})
	case errors.Is(err, errAdmin):
		reply(w, 403, object{"error": "Only admins can do this"})
	case errors.Is(err, errGone):
		reply(w, 404, object{"error": "This link has expired"})
	case errors.As(err, &user):
		reply(w, 400, object{"error": explain(err)})
	case r.Context().Err() != nil: // the viewer left
	default:
		log.Printf("%s: %s", r.URL.Path[:min(len(r.URL.Path), 12)], explain(err))
		reply(w, 502, object{"error": explain(err)})
	}
}

type userHandler func(w http.ResponseWriter, r *http.Request, u *User) (any, error)

func (a *App) member(next userHandler) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		u, err := a.user(r)
		if err != nil {
			return nil, err
		}
		if u.Kids > 0 && !kidsMay(r) {
			return nil, errKids
		}
		return next(w, r, u)
	}
}

func (a *App) admin(next userHandler) handler {
	return a.member(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		if u.Role != "owner" && u.Role != "admin" {
			return nil, errAdmin
		}
		return next(w, r, u)
	})
}

// passOn hands a request to one of the sign-in service's own routes, saying who asks.
func (a *App) passOn(path string) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		var body object
		if r.Method == "POST" {
			most := int64(mostAsked)
			if path == "prefs" { // with the order of every library, and groups of them
				most = mostPrefs
			}
			if err := readUpTo(w, r, &body, most); err != nil {
				return nil, err
			}
			if address, given := body["address"]; given { // only ever the one they are using right now, so it can't lock anyone out
				if at, err := url.Parse(fmt.Sprint(address)); err != nil || at.Host != r.Host || !isHTTP(at.String()) {
					return nil, userError("Open Mizly at that address first")
				}
			}
			delete(body, "add") // servers are added through /api/connect, which checks them
		}
		var out struct {
			Error string `json:"error"`
			Data  any    `json:"data"`
		}
		if err := a.ask(r.Context(), r.Method, path+"?user="+url.QueryEscape(u.ID), "", body, &out); err != nil {
			return nil, err
		}
		switch { // what the owner does can change what others may use
		case r.Method != "POST" || path == "prefs":
		case path == "connections" && u.Role != "owner":
			a.visitors.forget(u.ID)
		default:
			a.visitors.forget("")
		}
		if out.Error != "" {
			return nil, userError(out.Error)
		}
		return &out.Data, nil
	}
}

// read decodes a posted body. Requiring JSON means another site can't post here with a plain form.
func read(w http.ResponseWriter, r *http.Request, into any) error {
	return readUpTo(w, r, into, mostAsked)
}

const mostAsked, mostPrefs = 10_000, 300_000 // bytes

func readUpTo(w http.ResponseWriter, r *http.Request, into any, most int64) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return userError("Bad request")
	}
	line := http.NewResponseController(w)
	line.SetReadDeadline(time.Now().Add(readMost)) // somebody who never finishes the question doesn't keep a place
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, most)).Decode(into) != nil {
		return userError("Bad request")
	}
	line.SetReadDeadline(time.Time{}) // what comes back may take as long as it likes
	return nil
}

// ---------- routes

type playRequest struct {
	Room, Host, Server, ID, Title, Poster, Audio, Sub, Device string
	File                                                      string // one of several files of a title
	Name                                                      string // of that device
	Delay                                                     int    // seconds before a room moves on to this
	Quality                                                   int    // kbps, 0 for the original
	Can                                                       []string
	Draw, Extra                                               bool
}

func (d playRequest) title(on Adapter) roomTitle {
	if !validID.MatchString(d.Poster) {
		d.Poster = d.ID
	}
	return roomTitle{on, d.ID, short(d.Title, 200), d.Poster, d.Audio, d.Sub}
}

func (d playRequest) want(r *http.Request, u *User) Want {
	return Want{trackers: u.trackers, User: u.ID, On: screenOf(r), ID: d.ID, Audio: d.Audio, Sub: d.Sub, Kbps: d.Quality, Can: d.Can, File: d.File, Draw: d.Draw, Extra: d.Extra, Device: d.Device, About: aboutDevice(r.UserAgent(), d.Name)}
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(webFiles, "web")
	if a.local != nil && a.pages != nil {
		a.pages.serve(mux, a, web)
	} else {
		mux.Handle("/", website(web))
	}
	if a.local == nil && a.pages != nil {
		mux.HandleFunc("GET /apps/pages-2.bin", a.pages.hand)
	}
	if at := os.Getenv("HOMEPAGE"); at != "" { // such as mizly.org, with the page about Mizly
		mux.Handle(at+"/", website(os.DirFS(env("HOMEPAGE_FILES", "home"))))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	if a.local != nil {
		a.local.routes(mux)
		a.profileRoutes(mux)
	} else {
		mux.Handle("/api/auth/", a.authProxy())
	}
	// These are opened by video players, which send no sign-in, so they check the key. Only members are given one.
	mux.HandleFunc("GET /play/{key}/{rest...}", a.stream)
	mux.Handle("GET /play/{key}/-/subs", handler(a.subtitles))
	mux.Handle("GET /play/{key}/-/second/{track}", handler(a.secondSubs))
	mux.Handle("GET /play/{key}/-/fonts", handler(a.fonts))
	mux.Handle("GET /play/{key}/-/font/{n}", handler(a.font))
	mux.Handle("GET /play/{key}/-/looks", handler(a.looks))
	mux.Handle("GET /play/{key}/-/look/{n}", handler(a.lookAt))
	mux.Handle("POST /api/room/events", a.member(func(w http.ResponseWriter, r *http.Request, _ *User) (any, error) {
		a.roomEvents(w, r)
		return nil, nil
	}))
	mux.Handle("POST /api/room/act", a.member(func(w http.ResponseWriter, r *http.Request, _ *User) (any, error) { return a.roomAct(w, r) }))
	mux.Handle("GET /api/room/{room}/picture", a.member(func(w http.ResponseWriter, r *http.Request, _ *User) (any, error) { return a.roomPicture(w, r) }))
	mux.Handle("POST /api/room/play", a.member(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		var d playRequest
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.hub.JoinPlay(r.Context(), d.Room, d.want(r, u), u.all)
	}))
	mux.Handle("POST /api/ping/{key}", handler(a.ping))
	mux.Handle("POST /api/stop/{key}", handler(a.stop))

	mux.Handle("GET /api/home", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		off := strings.Split(r.URL.Query().Get("off"), ",") // servers they turned off, so nobody waits for one that's away for long
		home := slices.DeleteFunc(slices.Clone(u.all), func(a Adapter) bool { return slices.Contains(off, a.Conn().ID) }).Home(r.Context())
		home["servers"] = len(u.all)
		return home, nil
	}))
	mux.Handle("GET /api/search", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		in := u.all
		if one := r.URL.Query().Get("server"); one != "" { // the page asks each server by itself, so a slow one holds up nobody
			in = slices.DeleteFunc(slices.Clone(in), func(a Adapter) bool { return a.Conn().ID != one })
		}
		return in.Search(r.Context(), r.URL.Query().Get("q")), nil
	}))
	mux.Handle("GET /api/library", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		q := r.URL.Query()
		on, err := u.all.find(q.Get("server"), q.Get("id"))
		if err != nil {
			return nil, err
		}
		start, _ := strconv.Atoi(q.Get("start"))
		kids, _ := on.(*forKids)
		if kids != nil {
			on = kids.Adapter // so the next page still starts after this one
		}
		items, err := on.Items(r.Context(), q.Get("id"), q.Get("kind"), looking(q), max(0, start), 60)
		read := len(items)
		if kids != nil {
			items = kids.fit(r.Context(), items)
		}
		return object{"items": tag(on, items), "more": read == 60, "next": max(0, start) + read}, err
	}))
	mux.Handle("GET /api/count", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		q := r.URL.Query()
		on, err := u.all.find(q.Get("server"), q.Get("id"))
		if err != nil {
			return nil, err
		}
		n, err := on.Count(r.Context(), q.Get("id"), q.Get("kind"), looking(q))
		return object{"count": n}, err
	}))
	mux.Handle("GET /api/more", a.member(a.more))
	mux.Handle("GET /api/genres", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		q := r.URL.Query()
		on, err := u.all.find(q.Get("server"), q.Get("id"))
		if err != nil {
			return nil, err
		}
		genres, err := on.Genres(r.Context(), q.Get("id"), q.Get("kind"))
		return object{"genres": genres}, err
	}))
	mux.Handle("GET /api/item", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		id := r.URL.Query().Get("id")
		on, err := u.all.find(r.URL.Query().Get("server"), id)
		if err != nil {
			if here := a.shelf.instead(u, r.URL.Query().Get("server"), id); here != nil {
				return here, nil
			}
			return nil, err
		}
		ctx := r.Context()
		if r.URL.Query().Get("kind") == "show" {
			ctx = asShow(ctx)
		}
		if file := r.URL.Query().Get("file"); file != "" {
			ctx = aboutFile(ctx, file)
		}
		item, err := on.Item(ctx, id)
		if err != nil {
			if here := a.shelf.instead(u, on.Conn().ID, id); here != nil { // without internet, or without that server
				return here, nil
			}
			return nil, err
		}
		item.Server, item.ServerName = on.Conn().ID, on.Conn().Name
		return item, nil
	}))
	mux.Handle("POST /api/watched", a.member(a.watched))
	mux.Handle("POST /api/mark", a.member(a.mark))
	mux.Handle("GET /api/subs", a.member(a.findSubs))
	mux.Handle("POST /api/subs", a.member(a.addSub))
	mux.Handle("GET /api/pictures", a.member(a.pictures))
	mux.Handle("GET /poster", a.member(a.poster))
	start := func(do func(r *http.Request, u *User, on Adapter, d playRequest) (any, error)) handler {
		return a.member(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
			var d playRequest
			if err := read(w, r, &d); err != nil {
				return nil, err
			}
			on, err := u.all.find(d.Server, d.ID, d.Audio, d.Sub, d.File)
			if here := a.shelf.find(u, d.Server, d.ID); here != nil && r.URL.Path == "/api/play" && here.plays(d.Audio, d.Sub) {
				on, err = a.shelf.adapter(here, on), nil
			}
			if err != nil || d.ID == "" {
				return nil, errBadID
			}
			return do(r, u, on, d)
		})
	}
	mux.Handle("POST /api/play", start(func(r *http.Request, u *User, on Adapter, d playRequest) (any, error) {
		return a.hub.StartOwn(r.Context(), on, d.want(r, u))
	}))
	mux.Handle("POST /api/room/new", start(func(_ *http.Request, u *User, on Adapter, d playRequest) (any, error) {
		return a.hub.NewRoom(d.title(on), u.ID), nil
	}))
	mux.Handle("POST /api/room/pick", start(func(_ *http.Request, _ *User, on Adapter, d playRequest) (any, error) {
		return a.hub.PickForRoom(d.Room, d.Host, d.title(on), d.Delay)
	}))

	mux.Handle("GET /api/version", a.member(func(_ http.ResponseWriter, _ *http.Request, u *User) (any, error) {
		return object{"version": version, "watchlist": u.Kids == 0, "calendar": len(u.arrs) > 0, "downloads": a.shelf != nil, "cast": a.casts != nil, "sharp": 3}, nil
	}))
	mux.Handle("POST /api/clear", a.member(func(w http.ResponseWriter, _ *http.Request, _ *User) (any, error) {
		w.Header().Set("Clear-Site-Data", `"cache"`)
		return object{}, nil
	}))
	mux.Handle("POST /api/devices/events", a.member(a.deviceEvents))
	mux.Handle("POST /api/devices/state", a.member(a.deviceState))
	mux.Handle("POST /api/devices/do", a.member(a.deviceOrder))
	mux.Handle("POST /api/relay", a.member(a.relay))
	mux.Handle("POST /api/relay/{key}", a.member(a.relayed))
	mux.Handle("GET /api/connections", a.member(a.passOn("connections")))
	mux.Handle("POST /api/connections", a.member(a.passOn("connections")))
	mux.Handle("GET /api/prefs", a.member(a.passOn("prefs")))
	mux.Handle("POST /api/prefs", a.member(a.passOn("prefs")))
	mux.Handle("POST /api/connect", a.member(a.connect))
	mux.Handle("POST /api/connect/near", a.member(a.near))
	mux.Handle("POST /api/connect/people", a.member(a.people))
	mux.Handle("POST /api/connect/plex", a.member(a.startPlex))
	mux.Handle("GET /api/connect/plex/{key}", a.member(a.checkPlex))
	mux.Handle("POST /api/connect/quick", a.member(a.startQuick))
	mux.Handle("GET /api/connect/quick/{key}", a.member(a.checkQuick))

	a.seerrRoutes(mux)
	a.downloadRoutes(mux)
	a.castRoutes(mux)
	mux.Handle("GET /api/metadb", a.member(a.aboutMetaDB))
	mux.Handle("POST /api/metadb", a.member(a.connectMetaDB))
	mux.Handle("POST /api/metadb/code", a.member(a.startMetaDB))
	mux.Handle("GET /api/metadb/code/{key}", a.member(a.checkMetaDB))
	a.trackerRoutes(mux)
	mux.Handle("GET /api/calendar", a.member(a.calendar))
	mux.Handle("POST /api/calendar", a.member(a.connectArr))
	mux.Handle("GET /api/watchlist", a.member(a.watchlist))
	mux.Handle("GET /api/saved", a.member(a.isSaved))
	mux.Handle("POST /api/watchlist/drop", a.member(a.dropLater))
	mux.Handle("POST /api/watchlist/plex", a.member(a.addAccount))

	mux.Handle("GET /api/activity", a.admin(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		return u.all.Activity(r.Context()), nil
	}))
	mux.Handle("GET /api/admin", a.admin(func(http.ResponseWriter, *http.Request, *User) (any, error) {
		return a.hub.overview(), nil
	}))
	mux.Handle("GET /api/signing", a.owner(func(http.ResponseWriter, *http.Request, *User) (any, error) { return readSigning() }))
	mux.Handle("POST /api/signing", a.owner(a.sign))
	for _, path := range []string{"people", "settings"} {
		mux.Handle("GET /api/"+path, a.admin(a.passOn(path)))
		mux.Handle("POST /api/"+path, a.admin(a.passOn(path)))
	}

	https := strings.HasPrefix(os.Getenv("PUBLIC_URL"), "https:")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", csp)
		if https {
			h.Set("Strict-Transport-Security", "max-age=15552000") // half a year: a browser that was here never tries http again, where others could answer
		}
		if strings.HasSuffix(r.URL.Path, ".woff2") || strings.HasPrefix(r.URL.Path, "/lib/") { // libraries have their version in the name
			h.Set("Cache-Control", "max-age=604800")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *App) ping(w http.ResponseWriter, r *http.Request) (any, error) {
	var at struct {
		Place
		From string // how the video reaches them: "direct", "home", or "" for through Mizly
	}
	if err := read(w, r, &at); err != nil {
		return nil, err
	}
	play, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	a.hub.report(play, at.Place, at.From, false)
	play.track(at.Place)
	if at.Told {
		return object{}, nil
	}
	return object{}, errors.Join(play.on.Ping(r.Context(), play), play.remember(r.Context(), at.Place, false))
}

func (a *App) stop(w http.ResponseWriter, r *http.Request) (any, error) {
	var at struct {
		Place
		From string // how the video reaches them: "direct", "home", or "" for through Mizly
	}
	if err := read(w, r, &at); err != nil {
		return nil, err
	}
	play, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	a.hub.report(play, at.Place, at.From, true)
	play.track(at.Place)
	a.hub.mu.Lock()
	delete(a.hub.plays, r.PathValue("key"))
	a.hub.mu.Unlock()
	if at.Told {
		return object{}, nil
	}
	// The page may already be closing, so its going away must not cancel this.
	ctx := context.WithoutCancel(r.Context())
	return object{}, errors.Join(play.remember(ctx, at.Place, true), play.on.Stop(ctx, play))
}

// watched tells a person's other servers with the same title where they stopped, so all of them go on from there.
func (a *App) watched(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Place
		Also []struct{ Server, ID string }
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	if d.At < 0 || d.Length <= 0 || len(d.Also) > 20 {
		return nil, errBadID
	}
	var ask []job[any]
	for _, one := range d.Also {
		on, err := u.all.find(one.Server, one.ID)
		if err != nil || one.ID == "" {
			return nil, errBadID
		}
		if on.Conn().Own {
			ask = append(ask, job[any]{on, func(ctx context.Context) (any, error) {
				return nil, on.Remember(ctx, &Play{on: on, item: one.ID, Device: "mizly"}, d.Place, "stop")
			}})
		}
	}
	gather(context.WithoutCancel(r.Context()), ask) // the page may already be closing
	return object{}, nil
}

// mark changes what a person's own servers know about a title, or about a season: watched, unwatched, out of Continue Watching, or stars.
func (a *App) mark(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		What  string
		Stars float64
		Items []struct{ Server, ID string }
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"watched", "unwatched", "forget", "rate", "save", "unsave"}, d.What) || !(d.Stars >= 0 && d.Stars <= 5) || len(d.Items) == 0 || len(d.Items) > 50 {
		return nil, errBadID
	}
	var ask []job[any]
	var told []watchedOn
	for _, one := range d.Items {
		on, err := u.all.find(one.Server, one.ID)
		if err != nil || one.ID == "" {
			return nil, errBadID
		}
		if on.Conn().Own { // on a shared one it would change what its owner has seen
			ask = append(ask, job[any]{on, func(ctx context.Context) (any, error) { return nil, on.Mark(ctx, one.ID, d.What, d.Stars) }})
			told = append(told, watchedOn{on, one.ID})
		}
	}
	if len(ask) == 0 {
		return nil, userError("Someone shares this server with you in Mizly, so only they can change this")
	}
	if _, failed := gather(r.Context(), ask); len(failed) == len(ask) {
		return nil, userError(failed[0].Server + ": " + failed[0].Error)
	}
	if d.What != "forget" {
		u.trackers.tell(d.What, d.Stars, told...)
	}
	return object{}, nil
}

func (a *App) poster(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	id := r.URL.Query().Get("id")
	on, err := u.all.find(r.URL.Query().Get("server"), id)
	if err != nil || id == "" {
		return nil, errBadID
	}
	got, err := picture(w, r, on, id)
	if err != nil && a.shelf != nil {
		a.shelf.mu.Lock()
		at := slices.IndexFunc(a.shelf.all, func(d *download) bool { return d.User == u.ID && d.Server == on.Conn().ID && d.Item.Poster == id })
		var here *download
		if at >= 0 {
			here = a.shelf.all[at]
		}
		a.shelf.mu.Unlock()
		if here != nil {
			return nil, a.shelf.picture(w, here, r.URL.Query().Get("size"))
		}
	}
	return got, err
}

// roomPicture lets members see what the room is watching, also when it is on a server they do not have.
func (a *App) roomPicture(w http.ResponseWriter, r *http.Request) (any, error) {
	t, err := a.hub.roomTitle(r.PathValue("room"))
	if err != nil {
		return nil, err
	}
	return picture(w, r, t.on, t.poster)
}

func picture(w http.ResponseWriter, r *http.Request, on Adapter, id string) (any, error) {
	h := on.Headers("mizly")
	h.Set("Accept", "image/*")
	address := on.Conn().URL + on.Picture(id, r.URL.Query().Get("size"))
	res, err := send(r.Context(), on.Conn().client(), "GET", address, h, nil)
	if err == nil && res.StatusCode >= 300 && res.StatusCode < 400 { // art kept elsewhere: fetched without the token
		res.Body.Close()
		from, _ := url.Parse(address)
		to, bad := from.Parse(res.Header.Get("Location"))
		if bad != nil || !isHTTP(to.String()) {
			return nil, statusError(502)
		}
		res, err = send(r.Context(), on.Conn().client(), "GET", to.String(), http.Header{"Accept": {"image/*"}}, nil)
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	kind := res.Header.Get("Content-Type")
	if res.StatusCode != 200 || !strings.HasPrefix(kind, "image/") || strings.Contains(kind, "svg") {
		return nil, errGone
	}
	w.Header().Set("Content-Type", kind)
	// A browser shows the one it has at once, and after a day only asks whether it's still the same.
	w.Header().Set("Cache-Control", "private, max-age=86400, stale-while-revalidate=2592000")
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if len(raw) == 4<<20 { // too big to keep in memory, so it goes on as it comes
		w.Write(raw)
		io.Copy(w, res.Body)
		return nil, nil
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(raw))[:18]+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(raw))
	return nil, nil
}

func (a *App) stream(w http.ResponseWriter, r *http.Request) {
	fail := func(err error) {
		handler(func(http.ResponseWriter, *http.Request) (any, error) { return nil, err }).ServeHTTP(w, r)
	}
	key := r.PathValue("key")
	play, err := a.hub.play(key)
	if err != nil {
		fail(err)
		return
	}
	// The path as sent, so an escaped dot or slash is seen as such and refused.
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/play/"+key)
	target, err := play.target(path, r.URL.RawQuery)
	if err != nil {
		fail(err)
		return
	}
	server := play.on.Conn()
	h := play.on.Headers(play.Device)
	h.Set("Accept", "*/*")
	if v := r.Header.Get("Range"); v != "" {
		h.Set("Range", v)
	}
	if err := a.hub.admit(play); err != nil {
		fail(err)
		return
	}
	if inside, _ := server.home(); inside != "" && !play.HLS {
		if err := a.streamHome(w, r, server, target, h); err != nil {
			fail(err)
		}
		return
	}
	res, err := send(r.Context(), server.client(), "GET", server.URL+target, h, nil)
	if err != nil {
		fail(err)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 206 {
		reply(w, max(400, res.StatusCode), object{"error": explain(statusError(res.StatusCode))})
		return
	}
	if strings.HasSuffix(path, ".m3u8") {
		text, err := io.ReadAll(limited(res.Body))
		if err != nil {
			fail(err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, rewritePlaylist(string(text), server.URL, "/play/"+key, server.Token))
		return
	}
	kind := res.Header.Get("Content-Type")
	if !strings.HasPrefix(kind, "video/") && !strings.HasPrefix(kind, "audio/") {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := res.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(metered{w, a.hub}, res.Body)
}

// ---------- starting up

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// inPage runs Mizly as a part of a web page. Only a TV app has that (tv.go).
var inPage func()

func main() {
	if inPage != nil {
		inPage()
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := &App{hub: newHub(), pins: map[string]*plexPin{}, trustProxy: os.Getenv("TRUST_PROXY") == "1"}
	on, err := app.start(ctx, stop)
	if err != nil {
		log.Fatal("Mizly couldn't start: ", err)
	}
	web := newServer(app.routes())
	go func() {
		<-ctx.Done()
		web.Close()
	}()
	kept := make(chan struct{})
	go func() {
		if app.local == nil { // an app has no page that shows it
			app.hub.remember(ctx, filepath.Join(env("DATA_DIR", "data"), "busy.json"))
		}
		close(kept)
	}()
	if err := web.Serve(on); !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		stop()
	}
	<-kept
	time.Sleep(300 * time.Millisecond) // lets the sign-in service close its database
}

// newServer lets go of connections that nobody uses any more. Otherwise each would stay open for as long as Mizly runs, until there's no place for new ones.
func newServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: idleMost}
}

var idleMost, readMost = 2 * time.Minute, 20 * time.Second

// start gets who people are from the sign-in service, or inside an app from this device, and gives where to listen.
func (a *App) start(ctx context.Context, stop func()) (net.Listener, error) {
	if os.Getenv("MIZLY_LOCAL") == "1" {
		if err := a.openHere(ctx, env("DATA_DIR", "data"), os.Getenv("MIZLY_KEY")); err != nil {
			return nil, err
		}
		go func() { // the app holds the other end, so this ends with it, however it ends
			io.Copy(io.Discard, os.Stdin)
			stop()
		}()
		return listenLocal(a.local.key)
	}
	a.key, packs = rand.Text(), true
	authPort := env("AUTH_PORT", "3001")
	a.auth = &url.URL{Scheme: "http", Host: "127.0.0.1:" + authPort}
	auth := exec.CommandContext(ctx, "node", "--disable-warning=ExperimentalWarning", env("AUTH_SCRIPT", "auth/server.mjs"))
	auth.Env = append(os.Environ(), "AUTH_PORT="+authPort, "INTERNAL_KEY="+a.key)
	auth.Stdout, auth.Stderr = os.Stdout, os.Stderr
	auth.Cancel = func() error { return auth.Process.Signal(syscall.SIGTERM) }
	if err := auth.Start(); err != nil {
		return nil, fmt.Errorf("the sign-in service: %w", err)
	}
	go func() {
		if err := auth.Wait(); ctx.Err() == nil {
			log.Fatal("The sign-in service stopped: ", err)
		}
	}()
	a.pages = newPagesIn(env("DATA_DIR", "data"), env("MIZLY_PAGES", githubPages))
	a.pages.copies = true
	go a.pages.keepLooking(ctx, 10*time.Minute)
	log.Print("Mizly on port ", env("PORT", "8000"))
	return net.Listen("tcp", ":"+env("PORT", "8000"))
}

// looking reads how somebody wants to see a library.
func looking(q url.Values) Look {
	from := strings.ToUpper(q.Get("from"))
	if len(from) != 1 || from < "A" || from > "Z" {
		from = ""
	}
	return Look{Sort: q.Get("sort"), Genre: short(q.Get("genre"), 100), Unseen: q.Has("unseen"), From: from}
}
