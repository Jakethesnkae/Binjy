package main

// Titles kept for later. Jellyfin, Emby and Silo keep them as the person's favorites. Plex keeps a watchlist with the account, not on the server.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Variables only so that tests can stand in for them.
var plexDiscover, plexMetadata = "https://discover.provider.plex.tv", "https://metadata.provider.plex.tv"

const errNoAccount = userError("Connect your Plex account on the Watchlist page first")

// plexAccount is someone's sign-in to Plex itself. Unlike the one for a server it reaches the whole account, so it's only kept for who asks for it.
type plexAccount struct{ *Connection }

func (p plexAccount) call(ctx context.Context, method, address string, q url.Values, out any) error {
	return fetch(ctx, anywhere, method, address+"?"+q.Encode(), plexHeaders("mizly-"+p.user, p.Token), nil, out)
}

// Later is a title on the watchlist that none of the person's servers has.
type Later struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Year   string `json:"year"`
	Poster string `json:"poster"`
}

const mostLater, laterPage = 2000, 200 // titles of each list, the newest first, and how many to ask for at once

// saved lists the favorites on one server.
func (e *EmbyFamily) saved(ctx context.Context) ([]Card, error) {
	return e.list(ctx, url.Values{"Filters": {"IsFavorite"}, "IncludeItemTypes": {"Movie,Series"}, "SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "Limit": {strconv.Itoa(mostLater)}})
}

// plexKeys remembers what a Plex server calls a title that Plex's own site knows by its guid, or that it hasn't got it. Plex only looks up one guid at a time, and the keys all at once.
var plexKeys = struct {
	sync.Mutex
	known map[string]plexKey
}{known: map[string]plexKey{}}

type plexKey struct {
	keys  []string
	until time.Time
}

// byGUID finds the titles that this server has, in their order.
func (p *Plex) byGUID(ctx context.Context, guids []string, kind func(int) string) [][]Card {
	out := make([][]Card, len(guids))
	place, all := map[string]int{}, []string{} // by key, of those that were found before
	var ask []int
	plexKeys.Lock()
	for i, guid := range guids {
		k, ok := plexKeys.known[p.URL+" "+guid]
		if ok && time.Now().Before(k.until) {
			for _, key := range k.keys {
				place[key] = i
				all = append(all, key)
			}
		} else if strings.HasPrefix(guid, "plex://") {
			ask = append(ask, i)
		}
	}
	plexKeys.Unlock()
	var wait sync.WaitGroup
	var mu sync.Mutex
	busy := make(chan struct{}, 12) // so a long list doesn't flood a small server
	for some := range slices.Chunk(all, 50) {
		wait.Go(func() {
			busy <- struct{}{}
			defer func() { <-busy }()
			c, err := p.get(ctx, "/library/metadata/"+strings.Join(some, ","), "mizly", url.Values{"includeGuids": {"1"}})
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, m := range c.Metadata {
				if i, ok := place[m.RatingKey]; ok {
					out[i] = append(out[i], plexCards([]plexItem{m})...)
				}
			}
		})
	}
	wait.Wait()
	for _, i := range place { // gone, or there under another key
		if out[i] == nil {
			ask = append(ask, i)
		}
	}
	for _, i := range ask {
		wait.Go(func() {
			busy <- struct{}{}
			defer func() { <-busy }()
			c, err := p.get(ctx, "/library/all", "mizly", url.Values{"type": {kind(i)}, "guid": {guids[i]}, "includeGuids": {"1"}})
			if err != nil {
				return // a server that's off has none of them, for now
			}
			k := plexKey{until: time.Now().Add(10 * time.Minute)} // what isn't there may come
			for _, m := range c.Metadata {
				k.keys, k.until = append(k.keys, m.RatingKey), time.Now().Add(24*time.Hour)
			}
			plexKeys.Lock()
			if len(plexKeys.known) > 50_000 {
				clear(plexKeys.known)
			}
			plexKeys.known[p.URL+" "+guids[i]] = k
			plexKeys.Unlock()
			mu.Lock()
			defer mu.Unlock()
			out[i] = plexCards(c.Metadata)
		})
	}
	wait.Wait()
	return out
}

// watchlist reads the account's list and looks for each title on the person's Plex servers.
func (u *User) watchlist(ctx context.Context) ([]Card, []Later, error) {
	type title struct {
		plexItem
		Thumb string
	}
	var titles []title
	for len(titles) < mostLater {
		var got struct{ MediaContainer struct{ Metadata []title } }
		err := plexAccount{u.plex}.call(ctx, "GET", plexDiscover+"/library/sections/watchlist/all", url.Values{"sort": {"watchlistedAt:desc"},
			"X-Plex-Container-Start": {strconv.Itoa(len(titles))}, "X-Plex-Container-Size": {strconv.Itoa(laterPage)}}, &got)
		if err != nil {
			return nil, nil, err
		}
		page := got.MediaContainer.Metadata
		titles = append(titles, page...)
		if len(page) < laterPage {
			break
		}
	}
	found := make([][]Card, len(titles))
	var guids []string
	for _, t := range titles {
		guids = append(guids, t.GUID)
	}
	var wait sync.WaitGroup
	var mu sync.Mutex
	for _, a := range u.all {
		if p, ok := a.(*Plex); ok {
			wait.Go(func() {
				has := p.byGUID(ctx, guids, func(i int) string { return pickKind(titles[i].Type, "1", "2") })
				mu.Lock()
				defer mu.Unlock()
				for i := range titles {
					found[i] = append(found[i], tag(p, has[i])...)
				}
			})
		}
	}
	wait.Wait()
	cards, missing := []Card{}, []Later{}
	for i, t := range titles {
		cards = append(cards, found[i]...)
		if len(found[i]) == 0 && (t.Type == "movie" || t.Type == "show") {
			poster := ""
			if strings.HasPrefix(t.Thumb, "https://") {
				poster = t.Thumb
			}
			missing = append(missing, Later{t.RatingKey, t.Type, t.Title, year(t.Year), poster})
		}
	}
	return cards, missing, nil
}

func (a *App) watchlist(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var jobs []job[[]Card]
	plex := false // whether they have a Plex server, so a Plex account is worth asking for
	for _, on := range u.all {
		if e, ok := on.(*EmbyFamily); ok && on.Conn().Own {
			jobs = append(jobs, job[[]Card]{on, func(ctx context.Context) ([]Card, error) {
				cards, err := e.saved(ctx)
				return tag(e, cards), err
			}})
		} else if !ok {
			plex = true
		}
	}
	cards, missing := []Card{}, []Later{}
	account := ""
	var wait sync.WaitGroup
	var failed error
	if u.plex != nil {
		account = u.plex.ID
		wait.Go(func() { cards, missing, failed = u.watchlist(ctx) })
	}
	groups, problems := gather(ctx, jobs)
	wait.Wait()
	if failed != nil {
		cards, missing = []Card{}, []Later{}
		p := Problem{Server: "Plex", Error: explain(failed)}
		if account != "" && failed == statusError(401) {
			p.Error = "Plex no longer accepts this sign-in. Disconnect it below and connect it again"
		}
		problems = append(problems, p)
	}
	return object{"items": append(cards, slices.Concat(groups...)...), "missing": missing, "errors": problems, "plex": plex, "account": account, "favorites": len(jobs) > 0}, nil
}

// accountKey is what a title is called on Plex's own site: the last part of its public id.
func (p *Plex) accountKey(ctx context.Context, id string) (string, error) {
	if p.account == nil {
		return "", errNoAccount
	}
	m, err := p.metadata(ctx, id)
	if err != nil {
		return "", err
	}
	kind, key, _ := strings.Cut(strings.TrimPrefix(m.GUID, "plex://"), "/")
	if (kind != "movie" && kind != "show") || !validID.MatchString(key) {
		return "", userError("Plex doesn't recognize this title, so it can't go on the watchlist")
	}
	return key, nil
}

func (p *Plex) save(ctx context.Context, id string, on bool) error {
	key, err := p.accountKey(ctx, id)
	if err != nil {
		return err
	}
	return plexAccount{p.account}.save(ctx, key, on)
}

// isSaved says whether one title is on the watchlist.
func (a *App) isSaved(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	id := r.URL.Query().Get("id")
	on, err := u.all.find(r.URL.Query().Get("server"), id)
	if err != nil || id == "" {
		return nil, errBadID
	}
	if !on.Conn().Own {
		return object{"saved": false}, nil
	}
	switch on := on.(type) {
	case *EmbyFamily:
		var page struct {
			Items []struct{ UserData struct{ IsFavorite bool } }
		}
		err := on.get(r.Context(), "/Items", url.Values{"Ids": {id}}, &page)
		return object{"saved": len(page.Items) > 0 && page.Items[0].UserData.IsFavorite}, err
	case *Plex:
		key, err := on.accountKey(r.Context(), id)
		if err != nil {
			return object{"saved": false}, nil // pressing the button says why
		}
		var state json.RawMessage
		err = plexAccount{on.account}.call(r.Context(), "GET", plexMetadata+"/library/metadata/"+key+"/userState", nil, &state)
		return object{"saved": bytes.Contains(state, []byte(`"watchlistedAt"`))}, err // only there when it is
	}
	return nil, errBadID
}

func (p plexAccount) save(ctx context.Context, key string, on bool) error {
	what := "/actions/removeFromWatchlist"
	if on {
		what = "/actions/addToWatchlist"
	}
	return p.call(ctx, "PUT", plexDiscover+what, url.Values{"ratingKey": {key}}, nil)
}

// dropLater takes a title that's on no server off the Plex watchlist.
func (a *App) dropLater(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ ID string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	if u.plex == nil || !validID.MatchString(d.ID) {
		return nil, errBadID
	}
	return object{}, plexAccount{u.plex}.save(r.Context(), d.ID, false)
}

// addAccount keeps the approval someone gave on Plex's site for the account itself.
func (a *App) addAccount(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	pin, _, err := a.plexServers(r.Context(), u, d.Key)
	if err != nil {
		return nil, err
	}
	if pin.token == "" {
		return nil, userError("Plex didn't approve. Try again")
	}
	c := Connection{Type: "plexaccount", Name: "Plex", URL: plexTV, Token: pin.token, user: u.ID}
	var me struct {
		UUID, Title, Username string
	}
	if err := (plexAccount{&c}).call(r.Context(), "GET", plexTV+"/api/v2/user", nil, &me); err != nil {
		return nil, err
	}
	c.UserID = me.UUID
	return a.save(r.Context(), u, c, cmp.Or(me.Title, me.Username))
}
