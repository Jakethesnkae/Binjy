package main

// What keeps Mizly quick and standing with thousands of people on it.

import (
	"context"
	"crypto/sha256"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- who is signed in

const remembered = 30 * time.Second // how long someone who was removed could still get in

type visitor struct {
	ready chan struct{} // closed once user and err are known
	user  *User
	err   error
	at    time.Time
}

// visitors remembers whose cookie is whose, because asking the sign-in service each time is most of the work of a request.
type visitors struct {
	mu    sync.Mutex
	known map[[32]byte]*visitor
	swept time.Time
}

func (v *visitors) find(ctx context.Context, cookie string, ask func(context.Context) (*User, error)) (*User, error) {
	key := sha256.Sum256([]byte(cookie))
	v.mu.Lock()
	if now := time.Now(); now.Sub(v.swept) > remembered {
		v.swept = now
		for k, one := range v.known {
			if now.Sub(one.at) > remembered {
				delete(v.known, k)
			}
		}
	}
	one := v.known[key]
	if one == nil || time.Since(one.at) > remembered {
		one = &visitor{ready: make(chan struct{}), at: time.Now()}
		if v.known == nil {
			v.known = map[[32]byte]*visitor{}
		}
		v.known[key] = one
		go func() { // not tied to this one request, because others wait for the same answer
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			one.user, one.err = ask(ctx)
			if one.err != nil {
				v.mu.Lock()
				if v.known[key] == one {
					delete(v.known, key)
				}
				v.mu.Unlock()
			}
			close(one.ready)
		}()
	}
	v.mu.Unlock()
	select {
	case <-one.ready:
		return one.user, one.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// forget makes one person's changes count at once, or everyone's with "".
func (v *visitors) forget(user string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, one := range v.known {
		select {
		case <-one.ready:
			if user != "" && one.user != nil && one.user.ID != user {
				continue
			}
		default: // it may be reading how things were before
		}
		delete(v.known, k)
	}
}

// leave is for a cookie whose sign-in just changed.
func (v *visitors) leave(cookie string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.known, sha256.Sum256([]byte(cookie)))
}

// ---------- video that has to come through Mizly

// meter knows how much video went through here in the last half minute. A film loads ahead in bursts, so a shorter time says little.
type meter struct {
	mu   sync.Mutex
	sums [30]int64
	last int64 // the second the newest sum is for
}

func (m *meter) add(now time.Time, n int64) int64 { // call with 0 to only look; gives megabits a second
	m.mu.Lock()
	defer m.mu.Unlock()
	second := now.Unix()
	for range min(second-m.last, int64(len(m.sums))) {
		m.last++
		m.sums[m.last%int64(len(m.sums))] = 0
	}
	if m.last < second {
		clear(m.sums[:])
		m.last = second
	}
	m.sums[second%int64(len(m.sums))] += n
	total := int64(0)
	for _, s := range m.sums {
		total += s
	}
	return total * 8 / int64(len(m.sums)) / 1e6
}

// videoMost is how many megabits a second of video may go through Mizly, so it never fills the connection that everyone's pages need.
var videoMost = func() int64 {
	if n, err := strconv.ParseInt(os.Getenv("VIDEO_MBPS"), 10, 64); err == nil && n > 0 {
		return n
	}
	return 500
}()

const errFull = userError("Too many people are watching through Mizly right now. Try again in a few minutes. Servers this device can reach directly still work")

// room says how much is left: "" for enough, "low" for only smaller video, "full" for none for anyone new.
func (h *Hub) room() string {
	switch now := h.flow.add(time.Now(), 0); {
	case now >= videoMost:
		return "full"
	case now >= videoMost*6/10:
		return "low"
	}
	return ""
}

// admit lets a play go on through Mizly. Whoever is already watching always may.
func (h *Hub) admit(p *Play) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !p.through && h.room() == "full" {
		return errFull
	}
	p.through = true
	return nil
}

// metered counts video on its way out, as it goes.
type metered struct {
	http.ResponseWriter
	hub *Hub
}

func (m metered) Write(b []byte) (int, error) {
	n, err := m.ResponseWriter.Write(b)
	m.hub.carried.Add(int64(n))
	m.hub.flow.add(time.Now(), int64(n))
	return n, err
}

// ---------- pictures straight from the media server

var pictureSizes = []string{"", "wide", "card", "still", "logo", "2", "wide2", "card2", "still2", "wide3"}

const pictureID = "PICTURE" // the page puts a title's id here

// pictures tells the page how to get pictures from the person's own servers by itself. Only for their own sign-in, because it's in the address.
func (a *App) pictures(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var mu sync.Mutex
	var wait sync.WaitGroup
	out, homes := map[string]map[string]string{}, object{}
	for _, on := range u.all {
		wait.Go(func() {
			c := on.Conn()
			if c.Type == "plex" && r.URL.Query().Has("home") { // the apps find out ahead whether they're in the same home, because Plex allows more there
				if at := c.near(ctx); at != nil {
					at["here"] = c.sharesInternet(ctx, a.clientIP(r))
					mu.Lock()
					homes[c.ID] = at
					mu.Unlock()
				}
			}
			if !c.public(ctx) {
				return
			}
			q := on.Pass("mizly").Encode()
			sizes := map[string]string{}
			for _, size := range pictureSizes {
				at := on.Picture(pictureID, size)
				join := "?"
				if strings.Contains(at, "?") {
					join = "&"
				}
				sizes[size] = c.URL + at + join + q
			}
			mu.Lock()
			out[c.ID] = sizes
			mu.Unlock()
		})
	}
	wait.Wait()
	return object{"pictures": out, "homes": homes}, nil
}

// sharesInternet says whether someone at this address on the internet may well be in the server's own home.
func (c *Connection) sharesInternet(ctx context.Context, ip string) bool {
	server, err := url.Parse(c.URL)
	if err != nil || ip == "" {
		return false
	}
	at, _ := net.DefaultResolver.LookupHost(ctx, server.Hostname())
	return slices.Contains(append(at, c.Home...), ip)
}

// public says whether the person's own browser can and may go to this server by itself: their own sign-in, on an address on the internet.
func (c *Connection) public(ctx context.Context) bool {
	server, err := url.Parse(c.URL)
	if inside, _ := c.home(); !c.Own || err != nil || inside != "" {
		return false
	}
	return onInternet(ctx, server)
}
