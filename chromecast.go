package main

// Google's Cast, as a Chromecast speaks it: small messages with JSON in them over an encrypted connection.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

func randomKey() string { return rand.Text() }

// Chromecasts from before 2018 only take H.264, and show at most 1080p. The names of later ones say more.
var oldCast = regexp.MustCompile(`(?i)^(chromecast|google nest hub.*|google home hub)$`)

// ---------- finding them, over mDNS

func dnsName(name string) string {
	out := ""
	for _, part := range strings.Split(name, ".") {
		out += string(rune(len(part))) + part
	}
	return out + "\x00"
}

const castService = "_googlecast._tcp.local"

// The answer should come only to whoever asked.
var castQuestion = "\x00\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00" + dnsName(castService) + "\x00\x0c\x80\x01"

// dnsWords reads a name, which can go on elsewhere in the message, and gives where it ends.
func dnsWords(b []byte, at int) (string, int, bool) {
	var words []string
	end := -1
	for range 60 {
		if at >= len(b) {
			return "", 0, false
		}
		n := int(b[at])
		switch {
		case n == 0:
			if end < 0 {
				end = at + 1
			}
			return strings.Join(words, "."), end, true
		case n >= 192:
			if at+1 >= len(b) {
				return "", 0, false
			}
			if end < 0 {
				end = at + 2
			}
			at = (n&63)<<8 | int(b[at+1])
		case n > 63 || at+1+n > len(b):
			return "", 0, false
		default:
			words = append(words, string(b[at+1:at+1+n]))
			at += 1 + n
		}
	}
	return "", 0, false // it goes round in circles
}

// castTVs reads which Chromecasts an answer is about.
func castTVs(b []byte, from net.IP) (out []tv) {
	if len(b) < 12 || b[2]&128 == 0 {
		return nil
	}
	count := func(at int) int { return int(binary.BigEndian.Uint16(b[at:])) }
	at, ok := 12, true
	for range count(4) {
		if _, at, ok = dnsWords(b, at); !ok {
			return nil
		}
		at += 4
	}
	ports, said, hosts, ips := map[string]int{}, map[string]map[string]string{}, map[string]string{}, map[string]net.IP{}
	for range count(6) + count(8) + count(10) {
		var name string
		if name, at, ok = dnsWords(b, at); !ok || at+10 > len(b) {
			break
		}
		kind, long := count(at), count(at+8)
		at += 10
		if at+long > len(b) {
			break
		}
		data := b[at : at+long]
		switch {
		case kind == 33 && long > 6 && strings.HasSuffix(name, castService):
			ports[name] = int(binary.BigEndian.Uint16(data[4:]))
			hosts[name], _, _ = dnsWords(b, at+6)
		case kind == 16 && strings.HasSuffix(name, castService):
			said[name] = map[string]string{}
			for len(data) > 0 && int(data[0]) < len(data) {
				k, v, _ := strings.Cut(string(data[1:1+int(data[0])]), "=")
				said[name][k] = v
				data = data[1+int(data[0]):]
			}
		case kind == 1 && long == 4:
			ips[name] = net.IP(append([]byte{}, data...))
		}
		at += long
	}
	for name, about := range said {
		var can int
		fmt.Sscan(about["ca"], &can)
		if ports[name] == 0 || !validID.MatchString(about["id"]) || about["fn"] == "" || about["ca"] != "" && can&1 == 0 { // a speaker has no picture
			continue
		}
		ip := ips[hosts[name]]
		if ip == nil || !ip.IsPrivate() {
			ip = from
		}
		out = append(out, tv{ID: about["id"], Name: short(about["fn"], 60), Kind: "chromecast", Model: short(about["md"], 60), at: net.JoinHostPort(ip.String(), fmt.Sprint(ports[name]))})
	}
	return out
}

// ---------- talking to one

type castMessage struct {
	from, to, space, text string
}

func castField(n byte, s string) []byte {
	return append(binary.AppendUvarint([]byte{n<<3 | 2}, uint64(len(s))), s...)
}

func (m castMessage) bytes() []byte {
	b := []byte{0, 0, 0, 0, 1 << 3, 0} // its length comes in front, then version 0
	b = append(b, castField(2, m.from)...)
	b = append(b, castField(3, m.to)...)
	b = append(b, castField(4, m.space)...)
	b = append(b, 5<<3, 0) // text
	b = append(b, castField(6, m.text)...)
	binary.BigEndian.PutUint32(b, uint32(len(b)-4))
	return b
}

func readCast(from io.Reader) (m castMessage, err error) {
	var size [4]byte
	if _, err = io.ReadFull(from, size[:]); err != nil {
		return
	}
	n := binary.BigEndian.Uint32(size[:])
	if n > 1<<20 {
		return m, errors.New("too long")
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(from, b); err != nil {
		return
	}
	for len(b) > 0 {
		key, k := binary.Uvarint(b)
		if k <= 0 {
			return m, errors.New("not a message")
		}
		b = b[k:]
		v, k := binary.Uvarint(b)
		if k <= 0 {
			return m, errors.New("not a message")
		}
		b = b[k:]
		if key&7 != 2 {
			continue
		}
		if v > uint64(len(b)) {
			return m, errors.New("not a message")
		}
		text := string(b[:v])
		b = b[v:]
		switch key >> 3 {
		case 2:
			m.from = text
		case 3:
			m.to = text
		case 4:
			m.space = text
		case 6:
			m.text = text
		}
	}
	return m, nil
}

const (
	castSpace  = "urn:x-cast:com.google.cast."
	castLink   = castSpace + "tp.connection"
	castPulse  = castSpace + "tp.heartbeat"
	castBox    = castSpace + "receiver"
	castPlayer = castSpace + "media"
	castApp    = "CC1AD845" // Google's own player, which is on every Chromecast
	castUs     = "sender-mizly"
)

type castAnswer struct {
	Type      string
	RequestID int `json:"requestId"`
	Status    json.RawMessage
}

type cast struct {
	tv   tv
	mu   sync.Mutex
	line net.Conn
	last int
	wait map[int]chan castAnswer
	room string // the player's own address on the Chromecast
	run  string // and what to stop there
	film int    // what the player calls this film
	had  bool   // it had a film
}

func newCast(ctx context.Context, t tv) (*cast, error) {
	c := &cast{tv: t}
	return c, c.dial(ctx)
}

// dial opens the line. Call without mu.
func (c *cast) dial(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.line != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	// Every Chromecast makes its own certificate, a new one every few days, so there is nothing to check it against. Something at home that calls itself a Chromecast would
	// get the address of the film, and the sign-in for the media server with it, once someone picks it. That's so for every app that casts.
	line, err := (&tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, "tcp", c.tv.at)
	if err != nil {
		return err
	}
	c.line, c.wait = line, map[int]chan castAnswer{}
	go c.hear(line)
	c.say("receiver-0", castLink, `{"type":"CONNECT"}`)
	if c.room != "" { // the line was lost, and the film may well go on
		c.say(c.room, castLink, `{"type":"CONNECT"}`)
	}
	return nil
}

func (c *cast) say(to, space, text string) error { // call with mu held
	if c.line == nil {
		return net.ErrClosed
	}
	c.line.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := c.line.Write(castMessage{castUs, to, space, text}.bytes())
	return err
}

func (c *cast) hear(line net.Conn) {
	defer func() {
		line.Close()
		c.mu.Lock()
		if c.line == line {
			for _, w := range c.wait {
				close(w)
			}
			c.line, c.wait = nil, nil
		}
		c.mu.Unlock()
	}()
	for {
		line.SetReadDeadline(time.Now().Add(30 * time.Second)) // it says something every 5
		m, err := readCast(line)
		if err != nil {
			return
		}
		var a castAnswer
		if json.Unmarshal([]byte(m.text), &a) != nil {
			continue
		}
		c.mu.Lock()
		if m.space == castPulse && a.Type == "PING" {
			c.say(m.from, castPulse, `{"type":"PONG"}`)
		}
		if m.space == castLink && a.Type == "CLOSE" && m.from == c.room {
			c.room = ""
		}
		if w := c.wait[a.RequestID]; w != nil && a.RequestID != 0 {
			delete(c.wait, a.RequestID)
			w <- a
		}
		c.mu.Unlock()
	}
}

// ask sends a question and waits for its answer.
func (c *cast) ask(ctx context.Context, to, space string, what object) (castAnswer, error) {
	if err := c.dial(ctx); err != nil {
		return castAnswer{}, err
	}
	c.mu.Lock()
	if c.line == nil {
		c.mu.Unlock()
		return castAnswer{}, net.ErrClosed
	}
	c.last++
	id, w := c.last, make(chan castAnswer, 1)
	c.wait[id] = w
	what["requestId"] = id
	raw, _ := json.Marshal(what)
	err := c.say(to, space, string(raw))
	c.mu.Unlock()
	if err != nil {
		return castAnswer{}, err
	}
	select {
	case a, ok := <-w:
		if !ok {
			return a, net.ErrClosed
		}
		return a, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.wait, id)
		c.mu.Unlock()
		return castAnswer{}, ctx.Err()
	}
}

type castBoxState struct {
	Applications []struct{ AppID, SessionID, TransportID string }
	Volume       struct {
		Level float64
		Muted bool
	}
}

func (c *cast) box(ctx context.Context) (s castBoxState, err error) {
	a, err := c.ask(ctx, "receiver-0", castBox, object{"type": "GET_STATUS"})
	if err == nil {
		err = json.Unmarshal(a.Status, &s)
	}
	return s, err
}

// ready starts the player there, unless it runs.
func (c *cast) ready(ctx context.Context) error {
	s, err := c.box(ctx)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		for _, app := range s.Applications {
			if app.AppID == castApp && app.TransportID != "" {
				c.mu.Lock()
				defer c.mu.Unlock()
				if c.room != app.TransportID {
					c.room, c.run = app.TransportID, app.SessionID
					return c.say(c.room, castLink, `{"type":"CONNECT"}`)
				}
				return nil
			}
		}
		if try == 0 {
			a, err := c.ask(ctx, "receiver-0", castBox, object{"type": "LAUNCH", "appId": castApp})
			if err != nil {
				return err
			}
			if a.Type != "RECEIVER_STATUS" || json.Unmarshal(a.Status, &s) != nil {
				return errors.New("the player didn't start")
			}
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		if s, err = c.box(ctx); err != nil {
			return err
		}
	}
}

type castFilm struct {
	ID          int `json:"mediaSessionId"`
	PlayerState string
	IdleReason  string
	CurrentTime float64
	Media       struct{ Duration float64 }
}

func (c *cast) load(ctx context.Context, m media) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	film := object{"contentId": m.url, "contentUrl": m.url, "contentType": m.kind, "streamType": "BUFFERED", "duration": m.length,
		"metadata": object{"metadataType": 0, "title": m.title, "images": []object{{"url": m.picture}}}}
	if m.hls {
		film["hlsSegmentFormat"], film["hlsVideoSegmentFormat"] = "ts", "mpeg2_ts"
		if m.fmp4 {
			film["hlsSegmentFormat"], film["hlsVideoSegmentFormat"] = "fmp4", "fmp4"
		}
	}
	c.mu.Lock()
	to := c.room
	c.film, c.had = 0, false
	c.mu.Unlock()
	a, err := c.ask(ctx, to, castPlayer, object{"type": "LOAD", "media": film, "autoplay": true, "currentTime": m.start})
	if err != nil {
		return err
	}
	if a.Type != "MEDIA_STATUS" {
		return fmt.Errorf("the Chromecast said %s", a.Type)
	}
	c.films(a)
	return nil
}

// films reads what it plays, or nil for nothing.
func (c *cast) films(a castAnswer) *castFilm {
	var all []castFilm
	if json.Unmarshal(a.Status, &all) != nil || len(all) == 0 {
		return nil
	}
	c.mu.Lock()
	c.film, c.had = all[0].ID, true
	c.mu.Unlock()
	return &all[0]
}

func (c *cast) state(ctx context.Context) (s tvState, err error) {
	box, err := c.box(ctx)
	if err != nil {
		return s, err
	}
	if s.volume = box.Volume.Level; box.Volume.Muted {
		s.volume = 0
	}
	c.mu.Lock()
	to, had := c.room, c.had
	c.mu.Unlock()
	there := false
	for _, app := range box.Applications {
		there = there || app.TransportID == to && to != ""
	}
	if !there {
		s.left = had || to != ""
		return s, nil
	}
	a, err := c.ask(ctx, to, castPlayer, object{"type": "GET_STATUS"})
	if err != nil {
		return s, err
	}
	f := c.films(a)
	if f == nil { // it forgets a film a moment after it ended
		s.left = had
		return s, nil
	}
	s.at, s.length = f.CurrentTime, f.Media.Duration
	switch f.PlayerState {
	case "PAUSED":
		s.paused = true
	case "BUFFERING", "LOADING":
		s.loading = true
	case "IDLE":
		s.over, s.failed = f.IdleReason == "FINISHED", f.IdleReason == "ERROR"
		s.left = f.IdleReason == "CANCELLED" || f.IdleReason == "INTERRUPTED"
		s.loading = f.IdleReason == ""
	}
	return s, nil
}

func (c *cast) do(ctx context.Context, what string, to float64) error {
	c.mu.Lock()
	room, run, film := c.room, c.run, c.film
	c.mu.Unlock()
	var err error
	switch what {
	case "volume":
		_, err = c.ask(ctx, "receiver-0", castBox, object{"type": "SET_VOLUME", "volume": object{"level": to, "muted": false}})
	case "stop":
		_, err = c.ask(ctx, "receiver-0", castBox, object{"type": "STOP", "sessionId": run})
	case "seek":
		_, err = c.ask(ctx, room, castPlayer, object{"type": "SEEK", "mediaSessionId": film, "currentTime": to})
	default:
		_, err = c.ask(ctx, room, castPlayer, object{"type": strings.ToUpper(what), "mediaSessionId": film})
	}
	return err
}

func (c *cast) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.line != nil {
		c.say("receiver-0", castLink, `{"type":"CLOSE"}`)
		c.line.Close()
	}
}
