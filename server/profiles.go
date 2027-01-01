package main

// Several people on one device, inside an app. Each has their own sign-ins to the media servers, so their own Continue Watching, and their own settings.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// person is one profile. The one that's being used lies on top of the file, where versions from before profiles look too.
type person struct {
	ID          string          `json:"id"` // Plex knows this device by it
	Name        string          `json:"name,omitempty"`
	PIN         []byte          `json:"pin,omitempty"` // salt and hash
	Connections []*kept         `json:"connections"`
	Prefs       json.RawMessage `json:"prefs"`
	Kids        int             `json:"kids,omitempty"` // up to which age, for a child's profile
}

const mostProfiles = 12

var (
	pinShape    = regexp.MustCompile(`^\d{4}$`)
	errPIN      = userError("A PIN has 4 digits")
	errWrongPIN = userError("That PIN isn't right")
)

func hashPIN(salt []byte, pin string) []byte {
	sum, _ := pbkdf2.Key(sha256.New, pin, salt, 100_000, 32)
	return append(bytes.Clone(salt), sum...)
}

func (p *person) setPIN(pin string) error {
	if pin == "" {
		p.PIN = nil
		return nil
	}
	if !pinShape.MatchString(pin) {
		return errPIN
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	p.PIN = hashPIN(salt, pin)
	return nil
}

func newPerson(name, pin string) (*person, error) {
	name = strings.TrimSpace(short(name, 30))
	if name == "" {
		return nil, userError("Enter a name")
	}
	p := &person{ID: rand.Text(), Name: name, Prefs: json.RawMessage("{}")}
	return p, p.setPIN(pin)
}

// allowed checks a PIN, and makes guessing slow. Call with mu held.
func (l *local) allowed(p *person, pin string) error {
	if len(p.PIN) == 0 {
		return nil
	}
	if since := time.Since(l.has.WrongAt); l.has.Wrong >= 5 && since >= 0 && since < 30*time.Second { // less than 0: the clock was set back
		return userError("Too many tries. Wait half a minute")
	}
	if len(p.PIN) > 16 && subtle.ConstantTimeCompare(hashPIN(p.PIN[:16], pin), p.PIN) == 1 {
		if l.has.Wrong > 0 {
			l.has.Wrong = 0
			return l.save()
		}
		return nil
	}
	l.has.Wrong++
	l.has.WrongAt = time.Now()
	if err := l.save(); err != nil {
		return err
	}
	return errWrongPIN
}

// turnTo puts someone on top. Call with mu held.
func (l *local) turnTo(p *person) {
	if p.ID == l.has.ID {
		return
	}
	now := l.has.person
	l.has.Others = slices.DeleteFunc(l.has.Others, func(o *person) bool { return o.ID == p.ID })
	l.has.Others = append(l.has.Others, &now)
	l.has.person = *p
}

func (l *local) find(id string) *person { // call with mu held
	if id == l.has.ID {
		return &l.has.person
	}
	for _, p := range l.has.Others {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// drop removes a profile. Someone else, or a new empty one, takes the place of who was on top. Call with mu held.
func (l *local) drop(id string) {
	if id != l.has.ID {
		l.has.Others = slices.DeleteFunc(l.has.Others, func(p *person) bool { return p.ID == id })
	} else if len(l.has.Others) > 0 {
		l.has.person, l.has.Others = *l.has.Others[0], l.has.Others[1:]
	} else {
		l.has.person = person{ID: rand.Text(), Prefs: json.RawMessage("{}")}
	}
	l.locked = l.mustChoose()
}

// mustChoose says whether the app asks who is watching when it starts.
func (l *local) mustChoose() bool {
	return len(l.has.Others) > 0 || len(l.has.PIN) > 0
}

func (l *local) profiles() object { // call with mu held
	all := []object{}
	known := []object{} // servers that others here use, so nobody has to type an address twice
	people := append([]*person{&l.has.person}, l.has.Others...)
	for _, p := range people {
		all = append(all, object{"id": p.ID, "name": p.Name, "pin": len(p.PIN) > 0 || l.asksParent(p), "parent": l.asksParent(p), "kids": p.Kids, "now": p.ID == l.has.ID && !l.locked})
	}
	slices.SortFunc(all, func(a, b object) int {
		return cmp.Or(strings.Compare(strings.ToLower(a["name"].(string)), strings.ToLower(b["name"].(string))), strings.Compare(a["id"].(string), b["id"].(string)))
	})
	if !l.locked && l.has.Kids == 0 {
		mine := map[string]bool{}
		for _, c := range l.has.Connections {
			mine[c.URL] = true
		}
		for _, p := range l.has.Others {
			for _, c := range p.Connections {
				if !mine[c.URL] && slices.Contains([]string{"jellyfin", "emby", "silo"}, c.Type) {
					mine[c.URL] = true
					known = append(known, object{"type": c.Type, "name": c.Name, "address": c.URL})
				}
			}
		}
	}
	return object{"locked": l.locked, "profiles": all, "known": known, "parent": len(l.has.Parent) > 0}
}

// ---------- Plex Home

type homeUser struct {
	UUID      string `json:"uuid"`
	Title     string `json:"title"`
	Protected bool   `json:"protected"`
}

func plexHome(ctx context.Context, pin *plexPin) ([]homeUser, error) {
	var home struct{ Users []homeUser }
	err := fetch(ctx, anywhere, "GET", plexClients+"/api/v2/home/users", plexHeaders(pin.client, pin.token), nil, &home)
	return home.Users, err
}

// addHomeUser makes a profile of somebody in a Plex Home, with every server they may use.
func (a *App) addHomeUser(ctx context.Context, u *User, key, id, code string) (any, error) {
	pin, _, err := a.plexServers(ctx, u, key)
	if err != nil {
		return nil, err
	}
	if pin.token == "" {
		return nil, userError("Plex didn't approve. Try again")
	}
	users, err := plexHome(ctx, pin)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(users, func(h homeUser) bool { return h.UUID == id })
	if at < 0 {
		return nil, errBadID
	}
	who := users[at]
	q := url.Values{}
	if who.Protected {
		if !pinShape.MatchString(code) {
			return nil, errPIN
		}
		q.Set("pin", code)
	} else {
		code = ""
	}
	var as struct{ AuthToken string }
	err = fetch(ctx, anywhere, "POST", plexClients+"/api/v2/home/users/"+url.PathEscape(who.UUID)+"/switch?"+q.Encode(), plexHeaders(pin.client, pin.token), nil, &as)
	if errors.Is(err, statusError(401)) || errors.Is(err, statusError(403)) {
		return nil, errWrongPIN
	}
	if err != nil {
		return nil, err
	}
	p, err := newPerson(who.Title, code)
	if err != nil {
		return nil, err
	}
	// From here on it's the same as when they approve Mizly themselves.
	then, theirs := &User{ID: p.ID, Role: "owner"}, rand.Text()
	a.mu.Lock()
	a.pins[theirs] = &plexPin{user: p.ID, client: pin.client, token: as.AuthToken, made: time.Now()}
	a.mu.Unlock()
	_, servers, err := a.plexServers(ctx, then, theirs)
	if err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return nil, userError(p.Name + " can't use any Plex server yet. Share one with them in Plex first")
	}
	if err := a.enter(p); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, s := range servers[:min(len(servers), 50)] {
		ids = append(ids, s.ClientIdentifier)
	}
	answer, err := a.addPlex(ctx, then, theirs, ids)
	if failed, _ := answer.(object)["failed"].(object); err != nil || len(failed) == len(ids) {
		a.local.mu.Lock()
		defer a.local.mu.Unlock()
		if before := a.local.find(u.ID); before != nil {
			a.local.turnTo(before)
		}
		a.local.drop(p.ID)
		a.local.locked = false
		a.visitors.forget("")
		for _, why := range failed {
			err = userError(why.(string))
		}
		return nil, errors.Join(err, a.local.save())
	}
	return answer, nil
}

// enter adds a new profile and goes on as them.
func (a *App) enter(p *person) error {
	l := a.local
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.has.Others)+1 >= mostProfiles {
		return userError("That's as many profiles as fit")
	}
	l.has.Others = append(l.has.Others, p)
	l.turnTo(p)
	a.visitors.forget("")
	return l.save()
}

// ---------- what the pages ask

func (a *App) profileRoutes(mux *http.ServeMux) {
	l := a.local
	// inApp is for the app's own page, also while nobody has been chosen yet.
	type asked struct {
		ID, Name string
		PIN      *string // nil leaves it as it is
	}
	inApp := func(do func(asked) error) handler {
		return func(w http.ResponseWriter, r *http.Request) (any, error) {
			if !l.knows(strings.Join(r.Header["Cookie"], "; ")) {
				return nil, errSignIn
			}
			var d asked
			if do != nil {
				if err := read(w, r, &d); err != nil {
					return nil, err
				}
			}
			l.mu.Lock()
			defer l.mu.Unlock()
			if do != nil {
				if err := do(d); err != nil {
					return nil, err
				}
				a.visitors.forget("")
				if err := l.save(); err != nil {
					return nil, err
				}
			}
			return l.profiles(), nil
		}
	}
	mux.Handle("GET /api/profiles", inApp(nil))
	mux.Handle("POST /api/profiles/open", inApp(func(d asked) error {
		p := l.find(d.ID)
		if p == nil {
			return errBadID
		}
		if p.ID == l.has.ID && !l.locked {
			return nil
		}
		pin := ""
		if d.PIN != nil {
			pin = *d.PIN
		}
		asks := p
		if l.asksParent(p) {
			asks = &person{PIN: l.has.Parent}
		}
		if err := l.allowed(asks, pin); err != nil {
			return err
		}
		l.turnTo(p)
		l.locked = false
		return nil
	}))
	// Someone in a profile changes or removes only that one. Before one is chosen any can be removed, for a PIN that nobody remembers:
	// that only signs this device out, because what people watched is on their servers.
	mux.Handle("POST /api/profiles/remove", inApp(func(d asked) error {
		p := l.find(d.ID)
		if p == nil || !l.locked && d.ID != l.has.ID {
			return errBadID
		}
		if p.Kids > 0 || l.has.Kids > 0 && !l.locked {
			return userError("Turn off kids mode in this profile first")
		}
		l.drop(d.ID)
		return nil
	}))
	mux.Handle("POST /api/profiles/edit", inApp(func(d asked) error {
		if l.locked {
			return errSignIn
		}
		if l.has.Kids > 0 {
			return errKids
		}
		name := strings.TrimSpace(short(d.Name, 30))
		if name == "" {
			return userError("Enter a name")
		}
		if d.PIN != nil {
			if err := l.has.setPIN(*d.PIN); err != nil {
				return err
			}
		}
		l.has.Name = name
		return nil
	}))
	mux.Handle("POST /api/profiles/kids", func() handler {
		return func(w http.ResponseWriter, r *http.Request) (any, error) {
			if !l.knows(strings.Join(r.Header["Cookie"], "; ")) || l.waits() {
				return nil, errSignIn
			}
			var d struct {
				Age int
				PIN string
			}
			if err := read(w, r, &d); err != nil {
				return nil, err
			}
			l.mu.Lock()
			defer l.mu.Unlock()
			if err := l.setKids(d.Age, d.PIN); err != nil {
				return nil, err
			}
			a.visitors.forget("")
			return l.profiles(), l.save()
		}
	}())
	mux.Handle("POST /api/profiles/add", a.member(func(w http.ResponseWriter, r *http.Request, _ *User) (any, error) {
		var d struct{ Name, PIN string }
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		p, err := newPerson(d.Name, d.PIN)
		if err != nil {
			return nil, err
		}
		return object{}, a.enter(p)
	}))
	mux.Handle("GET /api/profiles/plex/{key}", a.member(func(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
		pin, _, err := a.plexServers(r.Context(), u, r.PathValue("key"))
		if err != nil {
			return nil, err
		}
		if pin.token == "" {
			return nil, userError("Plex didn't approve. Try again")
		}
		users, err := plexHome(r.Context(), pin)
		return object{"users": append([]homeUser{}, users...)}, err
	}))
	mux.Handle("POST /api/profiles/plex", a.member(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		var d struct{ Key, ID, PIN string }
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		return a.addHomeUser(r.Context(), u, d.Key, d.ID, d.PIN)
	}))
}
