package main

// Kids mode: a profile inside an app that only shows what's rated for an age. A parent's PIN is needed to leave it.
// Everything is held back here and not only on the page, so nothing a child can press gets around it.

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var errKids = userError("Not in kids mode")

// kidsAges are the choices: with 7 there's G and TV-Y7, with 10 also PG, with 14 also PG-13 and TV-14.
var kidsAges = []int{7, 10, 14}

var ratingAges = map[string]int{
	"g": 0, "tv-y": 0, "tv-g": 0, "u": 0, "uc": 0, "l": 0, "al": 0, "atp": 0, "e": 0, "ec": 0, "all": 0, "btl": 0, "approved": 10, "passed": 10, "tv-y7": 7, "tv-y7-fv": 7, "pg": 10, "tv-pg": 10,
	"pg-13": 13, "tv-14": 14, "m": 15, "r": 17, "tv-ma": 17, "nc-17": 18, "x": 18, "xxx": 18, "nr": -1, "ur": -1, "unrated": -1, "not rated": -1,
}
var ratingNumber = regexp.MustCompile(`^(?:fsk|ma|r|m|k|kr|btl|-|\+| )*(\d{1,2})(?:\+|a|ap|ar|pg| .*)?$`)

// ageOf reads a rating of any country, like "PG-13", "de/12" or "FSK 6". -1 is one that says nothing.
func ageOf(rated string) int {
	rated = strings.ToLower(strings.TrimSpace(rated))
	if at := strings.LastIndex(rated, "/"); at >= 0 { // Plex and Jellyfin write a country in front
		rated = rated[at+1:]
	}
	if len(rated) > 3 && rated[2] == '-' && !strings.HasPrefix(rated, "tv-") && !strings.HasPrefix(rated, "pg-") && !strings.HasPrefix(rated, "nc-") {
		rated = rated[3:] // "de-12"
	}
	if age, ok := ratingAges[rated]; ok {
		return age
	}
	if m := ratingNumber.FindStringSubmatch(rated); m != nil {
		age, _ := strconv.Atoi(m[1])
		return age
	}
	return -1
}

// forKids is a media server with everything left out that isn't rated, or for someone older.
type forKids struct {
	Adapter
	most int
}

func (k *forKids) may(rated string) bool { age := ageOf(rated); return age >= 0 && age <= k.most }

// fit keeps the titles that are allowed. Many episodes have no rating of their own, so then it's the show's.
func (k *forKids) fit(ctx context.Context, cards []Card) []Card {
	shows := map[string]string{}
	for _, c := range cards {
		if c.Kind == "episode" && c.rated == "" && c.Poster != "" {
			shows[c.Poster] = ""
		}
	}
	if len(shows) > 0 {
		k.ratings(ctx, shows)
	}
	return slices.DeleteFunc(slices.Clone(cards), func(c Card) bool {
		if c.Kind == "episode" && c.rated == "" {
			return !k.may(shows[c.Poster])
		}
		return !k.may(c.rated)
	})
}

// ratings fills in what these shows are rated.
func (k *forKids) ratings(ctx context.Context, shows map[string]string) {
	var ids []string
	for id := range shows {
		if validID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	var cards []Card
	switch on := k.Adapter.(type) {
	case *Plex:
		c, err := on.get(ctx, "/library/metadata/"+strings.Join(ids, ","), "mizly", nil)
		if err == nil {
			cards = plexCards(c.Metadata)
		}
	case *EmbyFamily:
		cards, _ = on.list(ctx, url.Values{"Ids": {strings.Join(ids, ",")}})
	}
	for _, c := range cards {
		shows[c.ID] = c.rated
	}
}

func (k *forKids) Rows(libraries []Library) []RowJob {
	jobs := k.Adapter.Rows(libraries)
	for i, run := range jobs {
		jobs[i] = func(ctx context.Context) ([]Row, error) {
			rows, err := run(ctx)
			for n := range rows {
				rows[n].Items = k.fit(ctx, rows[n].Items)
			}
			return rows, err
		}
	}
	return jobs
}

func (k *forKids) Items(ctx context.Context, library, kind string, look Look, start, size int) ([]Card, error) {
	cards, err := k.Adapter.Items(ctx, library, kind, look, start, size)
	return k.fit(ctx, cards), err
}

// Count gives none: the servers can only count what this child may not see too.
func (k *forKids) Count(context.Context, string, string, Look) (int, error) { return 0, nil }

func (k *forKids) Search(ctx context.Context, text string) ([]Card, error) {
	cards, err := k.Adapter.Search(ctx, text)
	return k.fit(ctx, cards), err
}

func (k *forKids) Item(ctx context.Context, id string) (*Item, error) {
	i, err := k.Adapter.Item(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(k.fit(ctx, []Card{i.Card})) == 0 {
		return nil, errKids
	}
	i.Trailer = nil // one says nothing about who it's for
	return i, nil
}

func (k *forKids) Play(ctx context.Context, w Want) (*Play, error) {
	if _, err := k.Item(ctx, w.ID); err != nil {
		return nil, err
	}
	return k.Adapter.Play(ctx, w)
}

// kidsMay says which requests a child's page makes. Anything new stays out until it's added here.
func kidsMay(r *http.Request) bool {
	switch r.URL.Path {
	case "/api/home", "/api/search", "/api/library", "/api/genres", "/api/more", "/api/item", "/api/watched", "/api/mark", "/api/pictures", "/poster", "/api/play", "/api/version",
		"/api/prefs", "/api/renew", "/api/devices/events", "/api/devices/state", "/api/devices/do", "/api/cast", "/api/cast/found", "/api/cast/play", "/api/cast/do", "/api/downloads/hold":
		return true
	case "/api/connections", "/api/subs", "/api/seerr", "/api/calendar", "/api/downloads":
		return r.Method == "GET"
	}
	return r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/downloads/")
}

// ---------- the profile

// kidsHere says whether any profile on this device is for a child. Call with mu held.
func (l *local) kidsHere() bool {
	return l.has.Kids > 0 || slices.ContainsFunc(l.has.Others, func(p *person) bool { return p.Kids > 0 })
}

// asksParent says whether going on as this profile takes the parent's PIN: from a child's, or when the app starts. Call with mu held.
func (l *local) asksParent(p *person) bool {
	return p.Kids == 0 && len(p.PIN) == 0 && l.kidsHere() && (l.locked || l.has.Kids > 0)
}

// setKids turns kids mode on or off for the profile that's being used. The first time, the PIN becomes the parent's.
func (l *local) setKids(most int, pin string) error { // call with mu held
	if most != 0 && !slices.Contains(kidsAges, most) {
		return errBadID
	}
	if len(l.has.Parent) == 0 {
		if !pinShape.MatchString(pin) {
			return errPIN
		}
		parent := person{}
		if err := parent.setPIN(pin); err != nil {
			return err
		}
		l.has.Parent = parent.PIN
	} else if err := l.allowed(&person{PIN: l.has.Parent}, pin); err != nil {
		return err
	}
	l.has.Kids = most
	if !l.kidsHere() {
		l.has.Parent = nil // the next time they choose a new one
	}
	return nil
}
