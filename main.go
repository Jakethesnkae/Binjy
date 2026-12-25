// Watchcloud: browse, play and watch together across Plex, Jellyfin, Emby and Silo.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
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
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var webFiles embed.FS

const csp = "default-src 'self'; style-src 'self' 'unsafe-inline'; media-src 'self' blob:; worker-src blob:; " +
	"img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

var (
	errSignIn = errors.New("sign in")
	errOwner  = errors.New("owner only")
)

type App struct {
	hub        *Hub
	auth       *url.URL // the Better Auth service, reachable only from this machine
	trustProxy bool
}

// ---------- signing in

func (a *App) user(r *http.Request) (*User, error) {
	if r.Header.Get("Cookie") == "" {
		return nil, errSignIn
	}
	var u *User
	h := http.Header{"Cookie": r.Header["Cookie"]}
	if err := fetch(r.Context(), "GET", a.auth.String()+"/internal/session", h, nil, &u); err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errSignIn
	}
	return u, nil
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
	}, ModifyResponse: func(r *http.Response) error {
		r.Header.Set("Cache-Control", "no-store")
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

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// ServeHTTP sends the returned value as JSON, or the error in words. A nil value means the handler already replied.
func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := h(w, r)
	var user userError
	switch {
	case err == nil:
		if body != nil {
			reply(w, 200, body)
		}
	case errors.Is(err, errSignIn):
		reply(w, 401, object{"error": "Sign in first"})
	case errors.Is(err, errOwner):
		reply(w, 403, object{"error": "Only the owner can do this"})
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

func (a *App) member(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if _, err := a.user(r); err != nil {
			return nil, err
		}
		return next(w, r)
	}
}

func (a *App) owner(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		u, err := a.user(r)
		if err != nil {
			return nil, err
		}
		if u.Role != "owner" {
			return nil, errOwner
		}
		return next(w, r)
	}
}

// read decodes a posted body. Requiring JSON means another site can't post here with a plain form.
func read(w http.ResponseWriter, r *http.Request, into any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return userError("Bad request")
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10000)).Decode(into) != nil {
		return userError("Bad request")
	}
	return nil
}

func number(r *http.Request, name string) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return -1
	}
	return n
}

// ---------- routes

type playRequest struct {
	Room, ID, Title, Audio, Sub string
	Server                      int
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(webFiles, "web")
	mux.Handle("/", http.FileServerFS(web))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	mux.Handle("/api/auth/", a.authProxy())
	// Guests hold a room or play key and nothing else, so these check the key and not the account.
	mux.HandleFunc("GET /play/{key}/{rest...}", a.stream)
	mux.Handle("POST /api/room", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d struct {
			Room, Member, Name string
			Set                *change
		}
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.hub.Sync(d.Room, d.Member, d.Name, d.Set)
	}))
	mux.Handle("POST /api/room/play", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d playRequest
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.hub.JoinPlay(r.Context(), d.Room)
	}))
	mux.Handle("POST /api/ping/{key}", handler(a.ping))
	mux.Handle("POST /api/stop/{key}", handler(a.stop))

	mux.Handle("GET /api/home", a.member(func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.hub.Home(r.Context()), nil }))
	mux.Handle("GET /api/search", a.member(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.hub.Search(r.Context(), r.URL.Query().Get("q")), nil
	}))
	mux.Handle("GET /api/library", a.member(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q, n := r.URL.Query(), number(r, "server")
		adapter, err := a.hub.adapter(n, q.Get("id"))
		if err != nil {
			return nil, err
		}
		items, err := adapter.Items(r.Context(), q.Get("id"), q.Get("kind"), max(0, number(r, "start")), 60)
		return object{"items": a.hub.tag(n, items), "more": len(items) == 60}, err
	}))
	mux.Handle("GET /api/item", a.member(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, n := r.URL.Query().Get("id"), number(r, "server")
		adapter, err := a.hub.adapter(n, id)
		if err != nil {
			return nil, err
		}
		item, err := adapter.Item(r.Context(), id)
		if err != nil {
			return nil, err
		}
		item.Server, item.ServerName = n, a.hub.servers[n].Name
		return item, nil
	}))
	mux.Handle("GET /poster", a.member(a.poster))
	mux.Handle("POST /api/play", a.member(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d playRequest
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.hub.StartPlay(r.Context(), d.Server, d.ID, d.Audio, d.Sub)
	}))
	mux.Handle("POST /api/room/new", a.member(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d playRequest
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.hub.NewRoom(d.Server, d.ID, d.Title, d.Audio, d.Sub)
	}))

	mux.Handle("GET /api/activity", a.owner(func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.hub.Activity(r.Context()), nil }))
	people := a.owner(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body, out any
		if r.Method == "POST" {
			if err := read(w, r, &body); err != nil {
				return nil, err
			}
		}
		return &out, fetch(r.Context(), r.Method, a.auth.String()+"/internal/people", nil, body, &out)
	})
	mux.Handle("GET /api/people", people)
	mux.Handle("POST /api/people", people)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", csp)
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			h.Set("Cache-Control", "max-age=604800")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *App) ping(_ http.ResponseWriter, r *http.Request) (any, error) {
	play, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	return object{}, a.hub.adapters[play.server].Ping(r.Context(), play)
}

func (a *App) stop(_ http.ResponseWriter, r *http.Request) (any, error) {
	play, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	a.hub.mu.Lock()
	delete(a.hub.plays, r.PathValue("key"))
	a.hub.mu.Unlock()
	// The page may already be closing, so its going away must not cancel this.
	return object{}, a.hub.adapters[play.server].Stop(context.WithoutCancel(r.Context()), play)
}

func (a *App) poster(w http.ResponseWriter, r *http.Request) (any, error) {
	id, n := r.URL.Query().Get("id"), number(r, "server")
	adapter, err := a.hub.adapter(n, id)
	if err != nil || id == "" {
		return nil, errBadID
	}
	base := a.hub.servers[n].URL
	h := adapter.Headers("watchcloud")
	h.Set("Accept", "image/*")
	address := base + adapter.Poster(id, r.URL.Query().Get("wide") != "")
	res, err := send(r.Context(), "GET", address, h, nil)
	if err == nil && res.StatusCode >= 300 && res.StatusCode < 400 { // art kept elsewhere: fetched without the token
		res.Body.Close()
		from, _ := url.Parse(address)
		to, bad := from.Parse(res.Header.Get("Location"))
		if bad != nil || !isHTTP(to.String()) {
			return nil, statusError(502)
		}
		res, err = send(r.Context(), "GET", to.String(), http.Header{"Accept": {"image/*"}}, nil)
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
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.Copy(w, res.Body)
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
	server := a.hub.servers[play.server]
	h := a.hub.adapters[play.server].Headers(play.Device)
	h.Set("Accept", "*/*")
	if v := r.Header.Get("Range"); v != "" {
		h.Set("Range", v)
	}
	res, err := send(r.Context(), "GET", server.URL+target, h, nil)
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
		text, err := io.ReadAll(res.Body)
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
	io.Copy(w, res.Body)
}

// ---------- starting up

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	servers, err := loadServers(os.Getenv("SERVERS"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	authPort := env("AUTH_PORT", "3001")
	auth := exec.CommandContext(ctx, "node", "--disable-warning=ExperimentalWarning", env("AUTH_SCRIPT", "auth/server.mjs"))
	auth.Env = append(os.Environ(), "AUTH_PORT="+authPort)
	auth.Stdout, auth.Stderr = os.Stdout, os.Stderr
	auth.Cancel = func() error { return auth.Process.Signal(syscall.SIGTERM) }
	if err := auth.Start(); err != nil {
		log.Fatal("Couldn't start the sign-in service: ", err)
	}

	app := &App{hub: newHub(servers), auth: &url.URL{Scheme: "http", Host: "127.0.0.1:" + authPort}, trustProxy: os.Getenv("TRUST_PROXY") == "1"}
	web := &http.Server{Addr: ":" + env("PORT", "8000"), Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := auth.Wait(); ctx.Err() == nil {
			log.Fatal("The sign-in service stopped: ", err)
		}
	}()
	go func() {
		<-ctx.Done()
		web.Close()
	}()
	log.Print("Watchcloud on port ", env("PORT", "8000"))
	if err := web.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		stop()
	}
	time.Sleep(300 * time.Millisecond) // lets the sign-in service close its database
}
