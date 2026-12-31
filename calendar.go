package main

// What's coming, from someone's own Sonarr and Radarr.

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Coming is one episode or movie that comes out. On is the day, or the exact time for an episode.
type Coming struct {
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Sub    string   `json:"sub"`
	Code   string   `json:"code"`
	On     string   `json:"on"`
	How    string   `json:"how,omitempty"` // for a movie: "cinema", "digital" or "disc"
	Here   bool     `json:"here"`          // downloaded already
	Poster string   `json:"poster"`
	IDs    []string `json:"ids,omitempty"`
}

type arrPictures []struct{ CoverType, RemoteURL string }

// poster is where the film databases keep it. Any other address stays out, so nobody's browser gets sent around.
func (all arrPictures) poster() string {
	for _, p := range all {
		at, err := url.Parse(p.RemoteURL)
		if err != nil || p.CoverType != "poster" || at.Scheme != "https" {
			continue
		}
		switch at.Host {
		case "image.tmdb.org":
			return strings.Replace(p.RemoteURL, "/original/", "/w342/", 1)
		case "artworks.thetvdb.com":
			return p.RemoteURL
		}
	}
	return ""
}

func arrIDs(tmdb, tvdb int, imdb string) (out []string) {
	if tmdb > 0 {
		out = append(out, "tmdb:"+strconv.Itoa(tmdb))
	}
	if tvdb > 0 {
		out = append(out, "tvdb:"+strconv.Itoa(tvdb))
	}
	if imdb != "" {
		out = append(out, "imdb:"+imdb)
	}
	return out
}

func (c *Connection) arr(ctx context.Context, path string, q url.Values, out any) error {
	return fetch(ctx, c.client(), "GET", c.URL+path+"?"+q.Encode(), http.Header{"X-Api-Key": {c.Token}}, nil, out)
}

// coming asks one of the two for what comes out between two days.
func (c *Connection) coming(ctx context.Context, from, to time.Time) ([]Coming, error) {
	q := url.Values{"start": {from.Format(time.RFC3339)}, "end": {to.Format(time.RFC3339)}, "includeSeries": {"true"}}
	out := []Coming{}
	if c.Type == "sonarr" {
		var got []struct {
			Title, AirDateUtc           string
			SeasonNumber, EpisodeNumber int
			HasFile                     bool
			Series                      struct {
				Title, ImdbID  string
				TmdbID, TvdbID int
				Images         arrPictures
			}
		}
		err := c.arr(ctx, "/api/v3/calendar", q, &got)
		for _, e := range got {
			if e.AirDateUtc != "" {
				out = append(out, Coming{Kind: "episode", Title: e.Series.Title, Sub: e.Title, Code: episodeCode(&e.SeasonNumber, &e.EpisodeNumber), On: e.AirDateUtc, Here: e.HasFile, Poster: e.Series.Images.poster(), IDs: arrIDs(e.Series.TmdbID, e.Series.TvdbID, e.Series.ImdbID)})
			}
		}
		return out, err
	}
	var got []struct {
		Title, ImdbID                              string
		Year, TmdbID                               int
		InCinemas, DigitalRelease, PhysicalRelease string
		HasFile                                    bool
		Images                                     arrPictures
	}
	err := c.arr(ctx, "/api/v3/calendar", q, &got)
	for _, m := range got {
		for _, d := range []struct{ how, on string }{{"cinema", m.InCinemas}, {"digital", m.DigitalRelease}, {"disc", m.PhysicalRelease}} {
			day, _, _ := strings.Cut(d.on, "T") // it's a day, written as midnight in London
			if day >= from.Format(time.DateOnly) && day <= to.Format(time.DateOnly) {
				out = append(out, Coming{Kind: "movie", Title: m.Title, Sub: year(m.Year), On: day, How: d.how, Here: m.HasFile, Poster: m.Images.poster(), IDs: arrIDs(m.TmdbID, 0, m.ImdbID)})
			}
		}
	}
	return out, err
}

const comingDays = 28

func (a *App) calendar(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	from := time.Now().UTC().Add(-24 * time.Hour).Truncate(24 * time.Hour)
	var ask []job[[]Coming]
	list := []object{}
	for _, c := range u.arrs {
		list = append(list, object{"id": c.ID, "type": c.Type, "name": c.Name})
		ask = append(ask, job[[]Coming]{&EmbyFamily{*c}, func(ctx context.Context) ([]Coming, error) {
			return c.coming(ctx, from, from.AddDate(0, 0, comingDays+2))
		}})
	}
	found, problems := gather(r.Context(), ask)
	items := slices.Concat(found...)
	slices.SortStableFunc(items, func(a, b Coming) int {
		return cmp.Or(strings.Compare(a.On, b.On), strings.Compare(a.Title, b.Title), strings.Compare(a.Code, b.Code))
	})
	for i := range problems { // their key doesn't run out, so it's not a sign-in to renew
		problems[i].Expired = ""
	}
	return object{"items": append([]Coming{}, items...), "from": list, "errors": problems}, nil
}

// connectArr finds out which of the two answers at an address, and keeps its key.
func (a *App) connectArr(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Address, Key string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	tries, err := addresses(d.Address)
	if err != nil {
		return nil, userError("Enter an address like 192.168.1.20:8989 or https://sonarr.example.com")
	}
	probe, cancel := context.WithTimeout(r.Context(), answerTime)
	defer cancel()
	at := func(i int) *Connection {
		return &Connection{URL: tries[i], Trusted: u.trusts(tries[i]), Own: true, Token: strings.TrimSpace(d.Key)}
	}
	best, errs := first(len(tries), func(int) time.Duration { return time.Second }, func(i int) error { // without the key: something else may be there
		var said struct{ Status string }
		c := at(i)
		err := fetch(probe, c.client(), "GET", c.URL+"/ping", nil, nil, &said)
		if err == nil && said.Status != "OK" {
			err = errOther
		}
		return err
	})
	if best < 0 {
		if private, ok := errs[len(errs)-1].(userError); ok {
			return nil, private
		}
		return nil, userError("No Sonarr or Radarr answered at that address. Check it, and that this device can reach it")
	}
	if err := openly(tries, best); err != nil {
		return nil, err
	}
	c := at(best)
	var info struct{ AppName, InstanceName string }
	if err := c.arr(r.Context(), "/api/v3/system/status", nil, &info); err != nil {
		if err == statusError(401) {
			return nil, userError("It didn't accept that key. It's under Settings, General in Sonarr or Radarr")
		}
		return nil, err
	}
	if c.Type = strings.ToLower(info.AppName); c.Type != "sonarr" && c.Type != "radarr" {
		return nil, userError("That's not Sonarr or Radarr")
	}
	c.Name = cmp.Or(info.InstanceName, info.AppName)
	return a.save(r.Context(), u, *c, "")
}
