package main

// A person's own screens: each open Binjy tells what it plays, and any of them can tell another what to do.
// Binjy only passes this on between screens signed in to the same account, and keeps nothing.

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

type device struct {
	id, name, kind string
	state          json.RawMessage // what its player says, or empty while nothing plays
	said           time.Time       // when it said so
	orders         []json.RawMessage
	stream         int // which connection counts: a second tab takes over from the first
	left           time.Time
	changed        chan struct{}
}

func tellDevices(all []*device) {
	for _, d := range all {
		select {
		case d.changed <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) device(user, id string) *device { // call with the hub locked
	if i := slices.IndexFunc(h.homes[user], func(d *device) bool { return d.id == id }); i >= 0 {
		return h.homes[user][i]
	}
	return nil
}

// deviceEvents adds a screen and keeps sending it the others and what it is told to do, until it hangs up.
func (a *App) deviceEvents(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var in struct{ ID, Name, Kind string }
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if in.Name = short(strings.TrimSpace(in.Name), 40); !validID.MatchString(in.ID) || in.Name == "" || !slices.Contains([]string{"tv", "phone", "tablet", "computer"}, in.Kind) {
		return nil, userError("Bad request")
	}
	h := a.hub
	h.mu.Lock()
	d := h.device(u.ID, in.ID)
	if d == nil {
		if len(h.homes[u.ID]) >= 30 {
			h.mu.Unlock()
			return nil, userError("Too many devices")
		}
		d = &device{id: in.ID}
		h.homes[u.ID] = append(h.homes[u.ID], d)
	} else {
		tellDevices([]*device{d}) // the older connection notices that it no longer counts
		d.state, d.orders = nil, nil
	}
	d.name, d.kind, d.changed = in.Name, in.Kind, make(chan struct{}, 1)
	d.stream++
	mine, changed := d.stream, d.changed
	tellDevices(h.homes[u.ID])
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if d.stream != mine {
			return
		}
		d.left = time.Now()
		time.AfterFunc(away, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if d.stream != mine {
				return // it came back
			}
			rest := slices.DeleteFunc(h.homes[u.ID], func(x *device) bool { return x == d })
			if h.homes[u.ID] = rest; len(rest) == 0 {
				delete(h.homes, u.ID)
			}
			tellDevices(rest)
		})
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		h.mu.Lock()
		if d.stream != mine {
			h.mu.Unlock()
			lines.Encode(object{"replaced": true})
			return nil, nil
		}
		list := []object{}
		for _, x := range h.homes[u.ID] {
			one := object{"id": x.id, "name": x.name, "kind": x.kind}
			if len(x.state) > 0 {
				one["state"], one["age"] = x.state, time.Since(x.said).Milliseconds()
			}
			list = append(list, one)
		}
		orders := d.orders
		d.orders = nil
		h.mu.Unlock()
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if lines.Encode(object{"devices": list, "orders": orders}) != nil || out.Flush() != nil {
			return nil, nil
		}
		select {
		case <-changed:
		case <-beat.C:
		case <-r.Context().Done():
			return nil, nil
		}
	}
}

func (a *App) deviceState(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var in struct {
		ID    string
		State json.RawMessage
	}
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	a.hub.mu.Lock()
	defer a.hub.mu.Unlock()
	d := a.hub.device(u.ID, in.ID)
	if d == nil {
		return nil, errGone
	}
	if d.state, d.said = in.State, time.Now(); string(in.State) == "null" {
		d.state = nil
	}
	tellDevices(a.hub.homes[u.ID])
	return object{}, nil
}

// deviceOrder passes an order on to other screens of the same person. They decide themselves what to do with it.
func (a *App) deviceOrder(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var in struct {
		To    []string
		Order json.RawMessage
	}
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	a.hub.mu.Lock()
	defer a.hub.mu.Unlock()
	sent := 0
	for _, id := range in.To {
		if d := a.hub.device(u.ID, id); d != nil && len(d.orders) < 50 {
			d.orders = append(d.orders, in.Order)
			tellDevices([]*device{d})
			sent++
		}
	}
	if sent == 0 {
		return nil, userError("That device isn't here anymore")
	}
	return object{"sent": sent}, nil
}
