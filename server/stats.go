package main

// How busy Mizly has been this week, for the admin page. It says how many, never who or what.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const history = 7 * 24 // hours

var keepEvery = time.Minute

type hour struct {
	At      int64 `json:"at"`      // hours since 1970
	Peak    int   `json:"peak"`    // the most people watching at once
	Carried int64 `json:"carried"` // bytes of video through Mizly
	// Straight is about how many bytes went from media servers to viewers without Mizly, by way and kind of server ("direct plex").
	Straight map[string]int64 `json:"straight"`
	Plays    map[string]int   `json:"plays"` // by how they play, on which screen and from which kind of server
}

// tally brings the current hour up to date and gives it. Call with mu held.
func (h *Hub) tally() *hour {
	now := time.Now().Unix() / 3600
	if n := len(h.hours); n == 0 || h.hours[n-1].At != now {
		h.hours = slices.DeleteFunc(append(h.hours, &hour{At: now, Plays: map[string]int{}, Straight: map[string]int64{}}), func(o *hour) bool { return o.At <= now-history })
	}
	t, carried := h.hours[len(h.hours)-1], h.carried.Load()
	t.Peak, t.Carried, h.counted = max(t.Peak, h.watching()), t.Carried+carried-h.counted, carried
	return t
}

// watching is how many are watching now. A player reports every 10 seconds, and pages ask for a play before anyone presses Play.
func (h *Hub) watching() int { // call with mu held
	n := 0
	for _, p := range h.plays {
		if p.began && time.Since(p.used) < 25*time.Second {
			n++
		}
	}
	return n
}

// report counts a play once, when its player reports for the first time, and what it got without Mizly since the last time.
// Nobody but the viewer and the media server sees that video, so it is worked out from the time watched and the file's bitrate.
func (h *Hub) report(p *Play, at Place, from string, over bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !p.heard.IsZero() && (p.from == "direct" || p.from == "home") {
		passed := min(time.Since(p.heard).Seconds(), 60)
		watched := at.At - p.last.At
		if watched < 0 || watched > 2*passed+2 { // they skipped
			watched = passed
			if p.last.Paused {
				watched = 0
			}
		}
		h.tally().Straight[p.from+" "+p.on.Conn().Type] += int64(watched*float64(p.kbps)) * 125
	}
	if over {
		return
	}
	p.from, p.last, p.heard = from, at, time.Now()
	if !p.began {
		p.began = true
		t := h.tally()
		t.Plays["how "+p.How]++
		t.Plays["on "+p.screen]++
		t.Plays["from "+p.on.Conn().Type]++
	}
}

// remember keeps the week in a file, so an update doesn't lose it. It returns once ctx is done and the last of it is kept.
func (h *Hub) remember(ctx context.Context, file string) {
	var old []*hour
	if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &old) == nil {
		h.mu.Lock()
		for _, o := range old {
			if o != nil && o.Plays == nil {
				o.Plays = map[string]int{}
			}
			if o != nil && o.Straight == nil { // from before this was counted
				o.Straight = map[string]int64{}
			}
		}
		h.hours = slices.DeleteFunc(old, func(o *hour) bool { return o == nil })
		h.mu.Unlock()
	}
	every := time.NewTicker(keepEvery)
	defer every.Stop()
	var kept []byte
	for {
		select {
		case <-ctx.Done():
		case <-every.C:
		}
		h.mu.Lock()
		h.tally()
		raw, _ := json.Marshal(h.hours)
		h.mu.Unlock()
		if !bytes.Equal(raw, kept) { // writing wears out a memory card
			if err := replaceFile(file, raw); err != nil {
				log.Print("couldn't keep the statistics: ", err)
			} else {
				kept = raw
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// overview is how busy this Mizly is and was.
func (h *Hub) overview() any {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tally()
	rooms := 0
	for _, r := range h.rooms {
		if slices.ContainsFunc(r.members, func(m *member) bool { return m.streams > 0 }) {
			rooms++
		}
	}
	straight := 0
	for _, p := range h.plays {
		if p.began && !p.last.Paused && time.Since(p.used) < 25*time.Second && (p.from == "direct" || p.from == "home") {
			straight += p.kbps
		}
	}
	hours, _ := json.Marshal(h.hours) // now, because they change once mu is free
	return object{"watching": h.watching(), "rooms": rooms, "flow": h.flow.add(time.Now(), 0), "straight": straight / 1000, "most": videoMost, "since": h.started.UnixMilli(), "version": version,
		"hours": json.RawMessage(hours), "machine": machine(env("DATA_DIR", "data"))}
}

// machine is how the computer Mizly runs on is doing. What can't be read stays out.
func machine(folder string) object {
	out := object{"cores": runtime.NumCPU()}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		if load, err := strconv.ParseFloat(strings.Fields(string(raw))[0], 64); err == nil {
			out["load"] = load
		}
	}
	raw, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.Lines(string(raw)) {
		if f := strings.Fields(line); len(f) > 1 && (f[0] == "MemTotal:" || f[0] == "MemAvailable:") {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			out[map[string]string{"MemTotal:": "memory", "MemAvailable:": "free"}[f[0]]] = kb * 1024
		}
	}
	if size, free, ok := disk(folder); ok {
		out["disk"], out["left"] = size, free
	}
	return out
}
