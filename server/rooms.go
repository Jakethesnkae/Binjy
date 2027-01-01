package main

// Watch-together rooms: a lobby, then everyone on the same moment. The room decides what plays and when;
// browsers follow it. Changes are pushed to everyone at once and take effect at an agreed moment.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	lead      = 400 * time.Millisecond // a change runs this long after it is sent, so it reaches everyone first
	patience  = 10 * time.Second       // how long the ready ones wait for the others
	holdEvery = 30 * time.Second       // how often one slow connection may hold the room up
	away      = 8 * time.Second        // a lost connection counts as leaving after this
	heirAfter = 3 * time.Minute        // how long a room waits for its host, who may only be looking for something to watch
)

type roomTitle struct {
	on                            Adapter
	id, title, poster, audio, sub string
}

type member struct {
	id, name string
	host     bool
	heir     bool // became the host because nobody else was
	ready    bool // in the lobby: said so. While waiting: has the video at the right place
	streams  int  // open connections
	left     time.Time
	held     time.Time // when they last made the room wait
	changed  chan struct{}
	spoke    []time.Time // lately
}

type Room struct {
	now      roomTitle
	user     string // whose account made the room
	host     string // proves who made the room
	everyone bool   // may everyone play, pause and skip
	started  bool   // false in the lobby
	take     int    // goes up when a title starts, so browsers know to load it
	step     int    // goes up with every change to what plays or where
	playing  bool
	pos      float64
	at       time.Time // when pos and playing count from; may lie just ahead
	waiting  bool      // until everyone has the video ready
	resume   bool      // whether to play once they have
	next     *roomTitle
	nextAt   time.Time
	used     time.Time
	members  []*member
	talk     []said // the last ones
	wishes   []*wish
	count    int // of both, so each has a number of its own
}

func (r *Room) position(t time.Time) float64 {
	if r.playing && t.After(r.at) {
		return r.pos + t.Sub(r.at).Seconds()
	}
	return r.pos
}

func (r *Room) member(id string) *member {
	if i := slices.IndexFunc(r.members, func(m *member) bool { return m.id == id }); i >= 0 {
		return r.members[i]
	}
	return nil
}

// inherit makes the one who has been here longest the host once the last host is gone, or nobody could start or choose anything any more.
func (r *Room) inherit() {
	if slices.ContainsFunc(r.members, func(m *member) bool { return m.host }) {
		return
	}
	if i := slices.IndexFunc(r.members, func(m *member) bool { return m.streams > 0 }); i >= 0 {
		r.members[i].host, r.members[i].heir = true, true
	}
}

func (r *Room) tellAll() {
	for _, m := range r.members {
		select {
		case m.changed <- struct{}{}:
		default: // they already know there is something new
		}
	}
}

func (r *Room) set(playing bool, pos float64) {
	r.step++
	r.waiting, r.playing, r.pos, r.at = false, playing, pos, time.Now().Add(lead)
}

// wait holds everyone at pos until they have the video there. Call with the hub locked.
func (h *Hub) wait(r *Room, pos float64, resume bool) {
	r.step++
	r.waiting, r.resume, r.playing, r.pos, r.at = true, resume, false, pos, time.Now()
	for _, m := range r.members {
		m.ready = false
	}
}

// settle ends the waiting once everyone here is ready, or when the ready ones have waited long enough.
func (h *Hub) settle(r *Room) {
	if !r.waiting {
		return
	}
	ready, missing := 0, 0
	for _, m := range r.members {
		if m.ready {
			ready++
		} else if m.streams > 0 {
			missing++
		}
	}
	if ready > 0 && missing == 0 {
		r.set(r.resume, r.pos)
	} else if ready == 1 && missing > 0 {
		step := r.step
		time.AfterFunc(patience, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if r.waiting && r.step == step {
				r.set(r.resume, r.pos)
				r.tellAll()
			}
		})
	}
}

func (h *Hub) load(r *Room, t roomTitle) {
	r.now, r.next, r.started, r.wishes = t, nil, true, nil
	r.take++
	h.wait(r, 0, true)
}

func (h *Hub) NewRoom(t roomTitle, user string) any {
	key, host := rand.Text(), rand.Text()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	thin(h.rooms, mostRooms, func(r *Room) (string, time.Time) { return r.user, r.used }, user)
	h.rooms[key] = &Room{now: t, user: user, host: host, everyone: true, used: time.Now()}
	return object{"room": key, "host": host}
}

func (h *Hub) isHost(r *Room, key string) bool {
	return subtle.ConstantTimeCompare([]byte(r.host), []byte(key)) == 1
}

// PickForRoom changes the title: right away into the lobby, or after a countdown while the room is watching.
func (h *Hub) PickForRoom(key, host string, t roomTitle, delay int) (any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[key]
	if r == nil {
		return nil, errGone
	}
	if !h.isHost(r, host) {
		return nil, userError("Only the host can choose what to watch")
	}
	r.used = time.Now()
	if !r.started || delay <= 0 {
		r.now, r.next, r.started, r.playing, r.waiting, r.pos = t, nil, false, false, false, 0
		r.step++
		for _, m := range r.members {
			m.ready = false
		}
		r.tellAll()
		return object{}, nil
	}
	wait := time.Duration(min(delay, 60)) * time.Second
	r.next, r.nextAt = &t, time.Now().Add(wait)
	next := r.next
	time.AfterFunc(wait, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if r.next == next { // not cancelled or replaced
			h.load(r, t)
			r.tellAll()
		}
	})
	r.tellAll()
	return object{}, nil
}

func (h *Hub) roomTitle(key string) (roomTitle, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.rooms[key]; r != nil {
		return r.now, nil
	}
	return roomTitle{}, errGone
}

// JoinPlay starts the room's title for one member. Someone with their own sign-in to the same media server gets
// the video straight from it, so the room itself only carries the remote. Everyone else gets it through Mizly.
func (h *Hub) JoinPlay(ctx context.Context, room string, w Want, mine sources) (any, error) {
	t, err := h.roomTitle(room)
	if err != nil {
		return nil, err
	}
	w.ID, w.Audio, w.Sub = t.id, t.audio, t.sub
	if on := mine.same(ctx, t.on.Conn()); on != nil {
		if answer, err := h.StartOwn(ctx, on, w); err == nil {
			return answer, nil
		}
	}
	answer, _, err := h.StartPlay(ctx, t.on, w) // never as their own: a guest must not get the host's sign-in
	return answer, err
}

// view is what one member sees of the room. Times are in milliseconds on this server's clock.
func (r *Room) view(me *member) any {
	now := time.Now()
	people, missing := []object{}, []string{}
	for _, m := range r.members {
		people = append(people, object{"name": m.name, "host": m.host, "ready": m.ready, "you": m == me})
		if r.waiting && !m.ready && m.streams > 0 {
			missing = append(missing, m.name)
		}
	}
	v := object{"now": now.UnixMilli(), "title": r.now.title, "poster": r.now.poster, "started": r.started, "take": r.take, "step": r.step, "playing": r.playing, "pos": r.pos,
		"talk": r.talkFor(me), "wishes": r.wishesFor(me), "at": r.at.UnixMilli(), "waiting": r.waiting, "missing": missing, "everyone": r.everyone, "host": me.host, "people": people}
	if me.heir { // their page needs it to choose what to watch
		v["key"] = r.host
	}
	if r.next != nil {
		v["next"] = object{"title": r.next.title, "at": r.nextAt.UnixMilli()}
	}
	return v
}

type roomCall struct {
	Room, Member, Name, Host, Do string
	Pos                          float64
	Step                         int
	On                           bool
	// For talking, and for voting on what to watch.
	Text, Title, Kind, Sub string
	IDs                    []string
	N                      int
}

// roomAct is one thing a member does. It answers with the room as it is afterwards.
func (a *App) roomAct(w http.ResponseWriter, req *http.Request) (any, error) {
	var d roomCall
	if err := read(w, req, &d); err != nil {
		return nil, err
	}
	h := a.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[d.Room]
	if r == nil {
		return nil, errGone
	}
	m := r.member(d.Member)
	if m == nil {
		return nil, userError("Join the room first")
	}
	if d.Pos < 0 || d.Pos > 1e6 || math.IsNaN(d.Pos) {
		return nil, userError("Bad position")
	}
	r.used = time.Now()
	now := time.Now()
	may := func(ok bool) error {
		if !ok {
			return userError("Only the host can do that")
		}
		return nil
	}
	var err error
	switch d.Do {
	case "": // just asking, which also measures the clock
		return r.view(m), nil
	case "ready":
		if !r.started {
			m.ready = d.On
		} else if r.waiting && d.Step == r.step {
			m.ready = true
			h.settle(r)
		}
	case "start":
		if err = may(m.host); err == nil && !r.started {
			h.load(r, r.now)
		}
	case "lobby":
		if err = may(m.host); err == nil {
			r.started, r.playing, r.waiting, r.next, r.pos = false, false, false, nil, 0
			r.step++
			for _, m := range r.members {
				m.ready = false
			}
		}
	case "everyone":
		if err = may(m.host); err == nil {
			r.everyone = d.On
		}
	case "stay":
		if err = may(m.host); err == nil {
			r.next = nil
		}
	case "play", "pause", "seek":
		if err = may(m.host || r.everyone); err != nil || !r.started {
			break
		}
		switch {
		case d.Do == "seek":
			h.wait(r, d.Pos, r.playing || r.waiting && r.resume)
		case r.waiting: // changes what happens once everyone is ready
			r.resume = d.Do == "play"
		case d.Do == "play" && !r.playing:
			r.set(true, r.position(now))
		case d.Do == "pause" && r.playing:
			r.set(false, r.position(now.Add(lead))) // where everyone will be when it takes effect
		}
	case "stall":
		// Someone's video ran dry: hold the room, but not for the same person over and over.
		if r.started && r.playing && d.Step == r.step && now.Sub(m.held) > holdEvery && len(r.members) > 1 {
			m.held = now
			h.wait(r, r.position(now), true)
		}
	default:
		err = r.party(m, d, now)
	}
	if err != nil {
		return nil, err
	}
	r.tellAll()
	return r.view(m), nil
}

// roomEvents joins the room and keeps sending it, one line each time something changes. Hanging up leaves.
func (a *App) roomEvents(w http.ResponseWriter, req *http.Request) {
	var d roomCall
	h := a.hub
	var r *Room
	var m *member
	_, err := func() (any, error) {
		if err := read(w, req, &d); err != nil {
			return nil, err
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if r = h.rooms[d.Room]; r == nil {
			return nil, errGone
		}
		if !validID.MatchString(d.Member) {
			return nil, userError("Bad request")
		}
		if d.Name = short(strings.TrimSpace(d.Name), 30); d.Name == "" {
			d.Name = "Someone"
		}
		if m = r.member(d.Member); m == nil {
			// Someone who reloaded the page comes back as a new member; their old self goes at once.
			r.members = slices.DeleteFunc(r.members, func(x *member) bool { return x.streams == 0 && x.name == d.Name })
			if len(r.members) >= 50 {
				return nil, userError("This room is full")
			}
			m = &member{id: d.Member}
			r.members = append(r.members, m)
		}
		m.name = d.Name
		m.host = h.isHost(r, d.Host) || m.heir
		m.streams++
		m.changed = make(chan struct{}, 1)
		r.used = time.Now()
		r.tellAll()
		return nil, nil
	}()
	if err != nil {
		handler(func(http.ResponseWriter, *http.Request) (any, error) { return nil, err }).ServeHTTP(w, req)
		return
	}
	changed := m.changed
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		m.streams--
		m.left = time.Now()
		h.settle(r) // nobody waits for someone who just left
		r.tellAll()
		time.AfterFunc(away, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if m.streams == 0 && time.Since(m.left) >= away {
				r.members = slices.DeleteFunc(r.members, func(x *member) bool { return x == m })
				r.tellAll()
				if m.host {
					time.AfterFunc(heirAfter, func() {
						h.mu.Lock()
						defer h.mu.Unlock()
						r.inherit()
						r.tellAll()
					})
				}
			}
		})
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // asks reverse proxies to pass lines on at once
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(10 * time.Second) // notices dead connections, and keeps proxies from closing quiet ones
	defer beat.Stop()
	for {
		h.mu.Lock()
		view := r.view(m)
		h.mu.Unlock()
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if lines.Encode(view) != nil || out.Flush() != nil {
			return
		}
		select {
		case <-changed:
		case <-beat.C:
		case <-req.Context().Done():
			return
		}
	}
}
