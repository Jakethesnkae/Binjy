package main

// A media server at home that Binjy can't reach from where it runs. The person's own apps, open in that home, fetch from it instead.
// Such a server's address looks like http://192-168-1-20-8096.its-id.home.binjy. The apps look there first, and then for the id,
// so it stays right when the server gets another number on the network.
// Menus and pictures come this way. Films go straight from the server to whoever is in that home, and only come this way for the rest, in pieces.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	atHome      = ".home.binjy"
	relayedMost = 16 << 20 // no picture or list is bigger, and films must not come this way
	relayWait   = 20 * time.Second
	piece       = 4 << 20
)

var (
	homeID     = regexp.MustCompile(`^[\w-]{6,80}$`) // the apps check for the same
	errNotHome = userError("This server only answers inside its own home. Open Binjy there, in the app for Windows or Android or in Chrome or Edge")
	helpers    = relays{open: map[string][]*helper{}, asked: map[string]question{}}
)

// helper is one open app.
type helper struct {
	asks chan object
	gone chan struct{}
	once sync.Once
}

func (h *helper) leave() { h.once.Do(func() { close(h.gone) }) }

type question struct {
	user   string
	answer chan *http.Response
}

type relays struct {
	mu    sync.Mutex
	open  map[string][]*helper // by person, the one that last had an answer first
	asked map[string]question
}

func (r *relays) of(user string) []*helper {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.open[user])
}

func (r *relays) drop(user string, h *helper) {
	h.leave()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open[user] = slices.DeleteFunc(r.open[user], func(x *helper) bool { return x == h }); len(r.open[user]) == 0 {
		delete(r.open, user)
	}
}

func (r *relays) prefer(user string, h *helper) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if at := slices.Index(r.open[user], h); at > 0 {
		r.open[user] = slices.Insert(slices.Delete(r.open[user], at, at+1), 0, h)
	}
}

// homeURL makes that address from where the app found the server.
func homeURL(found *url.URL, id string) string {
	where := "home"
	if ip := net.ParseIP(found.Hostname()).To4(); ip != nil && found.Scheme == "http" {
		where = strings.ReplaceAll(ip.String(), ".", "-") + "-" + cmp.Or(found.Port(), "80")
	}
	return "http://" + where + "." + id + atHome
}

// home is the server's id and where it was, if it only answers at home, or "".
func (c *Connection) home() (id, at string) {
	p, err := url.Parse(c.URL)
	if err != nil || !strings.HasSuffix(p.Host, atHome) {
		return "", ""
	}
	where, id, _ := strings.Cut(strings.TrimSuffix(p.Host, atHome), ".")
	if n := strings.Split(where, "-"); len(n) == 5 {
		at = "http://" + strings.Join(n[:4], ".") + ":" + n[4]
	}
	return id, at
}

// throughApp makes requests by way of this person's apps.
type throughApp struct{ user, kind, id, at string }

func (t throughApp) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(req.URL.Host, atHome) { // a picture kept elsewhere
		return outside.Transport.RoundTrip(req)
	}
	var body []byte
	if req.Body != nil {
		defer req.Body.Close()
		var err error
		if body, err = io.ReadAll(io.LimitReader(req.Body, 1<<20)); err != nil {
			return nil, err
		}
	}
	h := map[string]string{}
	for name := range req.Header {
		h[name] = req.Header.Get(name)
	}
	var tooBig *http.Response // this one won't, but another may
	for _, app := range helpers.of(t.user) {
		res, err := app.ask(req.Context(), t.user, object{"type": t.kind, "id": t.id, "tried": []string{t.at}, "method": req.Method, "path": req.URL.RequestURI(), "headers": h, "body": string(body)})
		if err != nil {
			return nil, err
		}
		if res == nil {
			continue
		}
		if res.Request = req; res.StatusCode != 413 {
			helpers.prefer(t.user, app)
			return res, nil
		}
		tooBig = res
	}
	if tooBig != nil {
		return tooBig, nil
	}
	return nil, errNotHome
}

// ask gives nil if this app isn't in that home, or doesn't answer.
func (h *helper) ask(ctx context.Context, user string, what object) (*http.Response, error) {
	key, answer := rand.Text(), make(chan *http.Response, 1)
	what["key"] = key
	helpers.mu.Lock()
	helpers.asked[key] = question{user, answer}
	helpers.mu.Unlock()
	defer func() {
		helpers.mu.Lock()
		delete(helpers.asked, key)
		helpers.mu.Unlock()
	}()
	late := time.NewTimer(relayWait)
	defer late.Stop()
	asks := h.asks
	for {
		select {
		case asks <- what:
			asks = nil
		case res := <-answer:
			return res, nil
		case <-h.gone:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-late.C: // a phone that fell asleep. It comes back by itself when it wakes up
			helpers.drop(user, h)
			return nil, nil
		}
	}
}

// relay keeps telling an app what to fetch, until it hangs up.
func (a *App) relay(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	if err := read(w, r, &struct{}{}); err != nil {
		return nil, err
	}
	app := &helper{asks: make(chan object), gone: make(chan struct{})}
	helpers.mu.Lock()
	if len(helpers.open[u.ID]) >= 30 {
		helpers.mu.Unlock()
		return nil, userError("Too many devices")
	}
	helpers.open[u.ID] = append([]*helper{app}, helpers.open[u.ID]...)
	helpers.mu.Unlock()
	defer helpers.drop(u.ID, app)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for next := (object{}); ; {
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if lines.Encode(next) != nil || out.Flush() != nil {
			return nil, nil
		}
		select {
		case next = <-app.asks:
		case <-beat.C:
			next = object{}
		case <-app.gone:
			return nil, nil
		case <-r.Context().Done():
			return nil, nil
		}
	}
}

// relayed takes what an app fetched. Status 0 means it isn't in that home.
func (a *App) relayed(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	status, err := strconv.Atoi(r.Header.Get("X-Status")) // a header of our own, so another site can't post here
	if err != nil || status != 0 && (status < 200 || status > 599) {
		return nil, userError("Bad request")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, relayedMost))
	if err != nil {
		return nil, err
	}
	helpers.mu.Lock()
	q, ok := helpers.asked[r.PathValue("key")]
	helpers.mu.Unlock()
	if !ok || q.user != u.ID {
		return nil, errGone
	}
	var res *http.Response
	if status != 0 {
		res = &http.Response{StatusCode: status, Status: strconv.Itoa(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}
		for ours, theirs := range map[string]string{"X-Type": "Content-Type", "X-Location": "Location", "X-Range": "Content-Range"} {
			if v := r.Header.Get(ours); v != "" {
				res.Header.Set(theirs, v)
			}
		}
	}
	select {
	case q.answer <- res:
	default: // it was answered already
	}
	return object{}, nil
}

var ranges = regexp.MustCompile(`^bytes=(\d*)-(\d*)$`)

// streamHome sends a film from a server that only answers at home, piece by piece, and has the next piece fetched while one is on its way.
func (a *App) streamHome(w http.ResponseWriter, r *http.Request, server *Connection, target string, h http.Header) error {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	type part struct {
		body        []byte
		kind        string
		from, total int64
		err         error
	}
	get := func(from, to int64) chan part {
		out := make(chan part, 1)
		go func() {
			h := h.Clone()
			h.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
			res, err := send(ctx, server.client(), "GET", server.URL+target, h, nil)
			if err != nil {
				out <- part{err: err}
				return
			}
			defer res.Body.Close()
			p := part{kind: res.Header.Get("Content-Type")}
			var end int64
			if n, _ := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &p.from, &end, &p.total); res.StatusCode != 206 || n != 3 || p.from != from {
				out <- part{err: statusError(res.StatusCode)}
				return
			}
			p.body, p.err = io.ReadAll(res.Body)
			if p.err == nil && len(p.body) == 0 {
				p.err = io.ErrUnexpectedEOF
			}
			out <- p
		}()
		return out
	}
	want := ranges.FindStringSubmatch(r.Header.Get("Range"))
	var from, to int64 = 0, -1 // up to the end
	if want != nil {
		from, _ = strconv.ParseInt(want[1], 10, 64)
		if want[2] != "" {
			to, _ = strconv.ParseInt(want[2], 10, 64)
		}
		if want[1] == "" { // the last so many bytes, which takes knowing how many there are
			size := <-get(0, 0)
			if size.err != nil {
				return size.err
			}
			from, to = max(0, size.total-to), -1
		}
	}
	last := func(from int64) int64 {
		if to >= 0 {
			return min(from+piece-1, to)
		}
		return from + piece - 1
	}
	now := <-get(from, last(from))
	if now.err != nil {
		return now.err
	}
	if to < 0 || to >= now.total {
		to = now.total - 1
	}
	if !strings.HasPrefix(now.kind, "video/") {
		now.kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", now.kind)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(to-from+1, 10))
	if want != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, now.total))
		w.WriteHeader(206)
	}
	for {
		from += int64(len(now.body))
		var next chan part
		if from <= to {
			next = get(from, last(from))
		}
		_, err := metered{w, a.hub}.Write(now.body)
		if err != nil || next == nil {
			return nil
		}
		if now = <-next; now.err != nil { // the player asks again from where it was cut off
			panic(http.ErrAbortHandler)
		}
	}
}
