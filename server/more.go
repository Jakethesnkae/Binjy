package main

// What leads on from a title: others like it, what else someone is in, and the collections and playlists of the media servers.

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// More takes "like" or "extras" with a title's id, "person" with a name, "collections" or "playlists" with nothing, and "collection" or "playlist" with the id of one.
// People go by name, because the same person has another number on every server.
func (e *EmbyFamily) More(ctx context.Context, what, of string) ([]Card, error) {
	fields := url.Values{"Fields": {"ProviderIds,OfficialRating,Width,Height"}}
	ask := func(path string, q url.Values) ([]Card, error) {
		for k, v := range fields {
			q[k] = v
		}
		var page struct{ Items []embyItem }
		err := e.get(ctx, path, q, &page)
		return embyCards(slices.DeleteFunc(page.Items, func(i embyItem) bool { return !slices.Contains([]string{"Movie", "Series", "Episode"}, i.Type) })), err
	}
	switch what {
	case "like":
		return ask("/Items/"+of+"/Similar", url.Values{"Limit": {"20"}})
	case "extras":
		var all []struct {
			ID              string `json:"Id"`
			Name, ExtraType string
		}
		err := e.get(ctx, e.own("/Items/", "/Items/")+of+"/SpecialFeatures", url.Values{}, &all)
		out := []Card{}
		for _, x := range all {
			if says, ok := extraKinds[strings.ToLower(x.ExtraType)]; ok && validID.MatchString(x.ID) {
				out = append(out, newCard(x.ID, "extra", x.Name, says, ""))
			}
		}
		return out, err
	case "person":
		return ask("/Items", url.Values{"Person": {of}, "Recursive": {"true"}, "IncludeItemTypes": {"Movie,Series"}, "SortBy": {"PremiereDate,SortName"}, "SortOrder": {"Descending"}, "Limit": {"200"}})
	case "collection":
		return ask("/Items", url.Values{"ParentId": {of}, "SortBy": {"PremiereDate,SortName"}, "Limit": {"500"}})
	case "playlist":
		return ask("/Playlists/"+of+"/Items", url.Values{"Limit": {"500"}})
	}
	var page struct {
		Items []struct {
			ID              string `json:"Id"`
			Name, MediaType string
			ChildCount      int
		}
	}
	err := e.get(ctx, "/Items", url.Values{"Recursive": {"true"}, "IncludeItemTypes": {map[string]string{"collections": "BoxSet", "playlists": "Playlist"}[what]}, "SortBy": {"SortName"}, "Fields": {"ChildCount"}, "Limit": {"1000"}}, &page)
	out := []Card{}
	for _, i := range page.Items {
		if i.MediaType != "Audio" {
			out = append(out, newCard(i.ID, strings.TrimSuffix(what, "s"), i.Name, titles(i.ChildCount), ""))
		}
	}
	return out, err
}

// extraKinds is what the media servers call them, in small letters. Trailers have a button of their own.
var extraKinds = map[string]string{"": "", "unknown": "", "other": "", "sample": "", "clip": "Clip", "short": "Short film", "scene": "Scene", "sceneorsample": "Scene", "deletedscene": "Deleted scene",
	"behindthescenes": "Behind the scenes", "interview": "Interview", "featurette": "Featurette"}

func titles(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 title"
	}
	return strconv.Itoa(n) + " titles"
}

func (p *Plex) More(ctx context.Context, what, of string) ([]Card, error) {
	switch what {
	case "like":
		c, err := p.get(ctx, "/library/metadata/"+of+"/related", "mizly", url.Values{"count": {"20"}, "includeGuids": {"1"}})
		out, seen := []Card{}, map[string]bool{of: true}
		for _, h := range c.Hub {
			for _, one := range plexCards(h.Metadata) {
				if (one.Kind == "movie" || one.Kind == "show") && !seen[one.ID] && len(out) < 20 {
					seen[one.ID] = true
					out = append(out, one)
				}
			}
		}
		return out, err
	case "extras":
		m, err := p.metadata(ctx, of)
		if err != nil {
			return nil, err
		}
		out := []Card{}
		for _, x := range m.Extras.Metadata {
			if says, ok := extraKinds[strings.ToLower(x.Subtype)]; ok && validID.MatchString(x.RatingKey) {
				out = append(out, newCard(x.RatingKey, "extra", x.Title, says, ""))
			}
		}
		return out, nil
	case "person":
		return p.with(ctx, of)
	case "collection":
		c, err := p.get(ctx, "/library/collections/"+of+"/children", "mizly", url.Values{"includeGuids": {"1"}})
		return plexCards(c.Metadata), err
	case "playlist":
		c, err := p.get(ctx, "/playlists/"+of+"/items", "mizly", url.Values{"includeGuids": {"1"}})
		return plexCards(c.Metadata), err
	case "playlists":
		c, err := p.get(ctx, "/playlists", "mizly", url.Values{"playlistType": {"video"}})
		return plexSets(c.Metadata, "playlist"), err
	}
	found, err := p.each(ctx, func(l Library) (*plexContainer, error) {
		return p.get(ctx, "/library/sections/"+l.ID+"/collections", "mizly", nil)
	})
	return plexSets(found, "collection"), err
}

// each asks all libraries at once.
func (p *Plex) each(ctx context.Context, ask func(Library) (*plexContainer, error)) ([]plexItem, error) {
	libraries, err := p.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	found, errs := make([][]plexItem, len(libraries)), make([]error, len(libraries))
	var wait sync.WaitGroup
	for i, l := range libraries {
		wait.Go(func() {
			var c *plexContainer
			if c, errs[i] = ask(l); errs[i] == nil {
				found[i] = c.Metadata
			}
		})
	}
	wait.Wait()
	if out := slices.Concat(found...); len(out) > 0 {
		return out, nil
	}
	return nil, cmp.Or(errs...)
}

// with finds what someone is in. Plex only knows people by a number, which its search tells.
func (p *Plex) with(ctx context.Context, name string) ([]Card, error) {
	c, err := p.get(ctx, "/hubs/search", "mizly", url.Values{"query": {name}, "limit": {"10"}})
	if err != nil {
		return nil, err
	}
	var asks [][2]string // which filter, and the number
	for _, h := range c.Hub {
		for _, d := range h.Directory {
			if (h.Type == "actor" || h.Type == "director") && strings.EqualFold(d.Tag, name) && validID.MatchString(d.ID.String()) && !slices.Contains(asks, [2]string{h.Type, d.ID.String()}) {
				asks = append(asks, [2]string{h.Type, d.ID.String()})
			}
		}
	}
	all := []plexItem{}
	for _, one := range asks[:min(len(asks), 4)] {
		var found []plexItem
		if found, err = p.each(ctx, func(l Library) (*plexContainer, error) {
			return p.section(ctx, l.ID, url.Values{"type": {pickKind(l.Kind, "1", "2")}, one[0]: {one[1]}}, 0, 200)
		}); err != nil {
			return nil, err
		}
		for _, i := range found {
			if !slices.ContainsFunc(all, func(o plexItem) bool { return o.RatingKey == i.RatingKey }) {
				all = append(all, i)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b plexItem) int { return cmp.Compare(b.Year, a.Year) })
	return plexCards(all), nil
}

// Plex draws the poster of most collections and playlists itself, and keeps it elsewhere than other posters.
var plexDrawn = regexp.MustCompile(`^/(?:library/(collection)s|(playlist)s)/(\d+)/composite/(\d+)$`)

func plexSets(items []plexItem, kind string) []Card {
	out := []Card{}
	for _, i := range items {
		if i.PlaylistType != "" && i.PlaylistType != "video" || i.Subtype != "" && i.Subtype != "movie" && i.Subtype != "show" && i.Subtype != "episode" || !validID.MatchString(i.RatingKey) {
			continue
		}
		poster := ""
		if m := plexDrawn.FindStringSubmatch(cmp.Or(i.Thumb, i.Composite)); m != nil {
			poster = "drawn-" + m[1] + m[2] + "-" + m[3] + "-" + m[4]
		}
		n, _ := i.ChildCount.Int64()
		out = append(out, newCard(i.RatingKey, kind, i.Title, titles(max(int(n), i.LeafCount)), poster))
	}
	return out
}

func plexThumb(id, art string) string {
	if parts := strings.Split(id, "-"); len(parts) == 4 && parts[0] == "drawn" {
		if parts[1] == "playlist" {
			return "/playlists/" + parts[2] + "/composite/" + parts[3]
		}
		return "/library/collections/" + parts[2] + "/composite/" + parts[3]
	}
	return "/library/metadata/" + id + "/" + art
}

// More leaves out what a child may not see. Names of collections say nothing about who they're for, so those stay out altogether.
func (k *forKids) More(ctx context.Context, what, of string) ([]Card, error) {
	if what == "collections" || what == "playlists" {
		return []Card{}, nil
	}
	cards, err := k.Adapter.More(ctx, what, of)
	return k.fit(ctx, cards), err
}

func (a *App) more(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	q := r.URL.Query()
	what, of := q.Get("what"), q.Get("id")
	in := u.all
	switch what {
	case "like", "extras", "collection", "playlist":
		on, err := u.all.find(q.Get("server"), of)
		if err != nil || of == "" {
			return nil, errBadID
		}
		in = sources{on}
	case "person":
		if of = strings.TrimSpace(short(q.Get("name"), 100)); of == "" {
			return nil, errBadID
		}
	case "collections", "playlists":
	default:
		return nil, errBadID
	}
	var ask []job[[]Card]
	for _, on := range in {
		ask = append(ask, job[[]Card]{on, func(ctx context.Context) ([]Card, error) { return on.More(ctx, what, of) }})
	}
	found, problems := gather(r.Context(), ask)
	items := []Card{}
	for n, cards := range found {
		items = append(items, tag(in[n], cards)...)
	}
	return object{"items": items, "errors": problems}, nil
}
