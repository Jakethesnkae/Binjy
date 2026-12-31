package main

// The small pictures that show where a skip will land. The media server made them; most only do that once their owner turned it on.

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Looks says how a title's small pictures are laid out. Several can be in one image: Wide of them next to each other, High of those rows.
type Looks struct {
	Every float64 `json:"every"` // seconds from one to the next, or 0 when there are none
	Count int     `json:"count"`
	Wide  int     `json:"wide"`
	High  int     `json:"high"`
	Shape float64 `json:"shape"` // how much wider than high one is, or 0 when the server doesn't say
	image func(n int) string
}

func (l *Looks) images() int { return (l.Count + l.Wide*l.High - 1) / (l.Wide * l.High) }

func (p *Plex) Looks(ctx context.Context, id string) (*Looks, error) {
	m, err := p.metadata(ctx, id)
	if err != nil || len(m.Media) == 0 || len(m.Media[0].Part) == 0 || !strings.Contains(m.Media[0].Part[0].Indexes, "sd") {
		return &Looks{}, err
	}
	const every = 5 // Plex takes any moment, and gives the nearest it has
	part := m.Media[0].Part[0].ID.String()
	return &Looks{Every: every, Count: int(m.Duration/1000/every) + 1, Wide: 1, High: 1, image: func(n int) string {
		return "/library/parts/" + part + "/indexes/sd/" + strconv.Itoa(n*every*1000)
	}}, nil
}

func (e *EmbyFamily) Looks(ctx context.Context, id string) (*Looks, error) {
	if e.Type == "emby" {
		var set struct {
			AspectRatio float64
			Thumbnails  []struct {
				PositionTicks float64
				ImageTag      string
			}
		}
		if err := e.get(ctx, "/Items/"+id+"/ThumbnailSet", url.Values{"Width": {"320"}}, &set); err != nil || len(set.Thumbnails) < 2 {
			return &Looks{}, err
		}
		all := set.Thumbnails
		return &Looks{Every: (all[len(all)-1].PositionTicks - all[0].PositionTicks) / 1e7 / float64(len(all)-1), Count: len(all), Wide: 1, High: 1, Shape: set.AspectRatio, image: func(n int) string {
			return "/Items/" + id + "/Images/Thumbnail?" + url.Values{"maxWidth": {"320"}, "quality": {"80"}, "tag": {all[n].ImageTag}, "PositionTicks": {strconv.FormatInt(int64(all[n].PositionTicks), 10)}}.Encode()
		}}, nil
	}
	type tiles struct{ Width, Height, TileWidth, TileHeight, ThumbnailCount, Interval int }
	var page struct {
		Items []struct {
			MediaSources []embySource
			Trickplay    map[string]map[string]tiles // by file, then by width
		}
	}
	if err := e.get(ctx, "/Items", url.Values{"Ids": {id}, "Fields": {"Trickplay,MediaSources"}}, &page); err != nil || len(page.Items) == 0 || len(page.Items[0].MediaSources) == 0 {
		return &Looks{}, err
	}
	file := page.Items[0].MediaSources[0].ID // the one that plays
	var best tiles
	for _, t := range page.Items[0].Trickplay[file] {
		if best.Width == 0 || math.Abs(float64(t.Width-320)) < math.Abs(float64(best.Width-320)) {
			best = t
		}
	}
	if best.Width <= 0 || best.Height <= 0 || best.Interval <= 0 || best.ThumbnailCount <= 0 || best.TileWidth <= 0 || best.TileHeight <= 0 {
		return &Looks{}, nil
	}
	return &Looks{Every: float64(best.Interval) / 1000, Count: best.ThumbnailCount, Wide: best.TileWidth, High: best.TileHeight, Shape: float64(best.Width) / float64(best.Height), image: func(n int) string {
		return fmt.Sprintf("/Videos/%s/Trickplay/%d/%d.jpg?mediaSourceId=%s", id, best.Width, n, url.QueryEscape(file))
	}}, nil
}

// look asks the media server once per play. One that doesn't know the question has none.
func (p *Play) look(ctx context.Context) (*Looks, error) {
	p.looking.Lock()
	defer p.looking.Unlock()
	if p.looks == nil {
		l, err := p.on.Looks(ctx, p.item)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || !(l.Every > 0) || l.Count > 100_000 {
			l = &Looks{}
		}
		p.looks = l
	}
	return p.looks, nil
}

func (a *App) looks(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	return p.look(r.Context())
}

const mostLook = 8 << 20 // one image, also with a hundred pictures in it

func (a *App) lookAt(w http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.hub.play(r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	l, err := p.look(r.Context())
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 || l.Every == 0 || n >= l.images() {
		return nil, errGone
	}
	c := p.on.Conn()
	h := p.on.Headers(p.Device)
	h.Set("Accept", "image/*")
	res, err := send(r.Context(), c.client(), "GET", c.URL+l.image(n), h, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	kind := cmp.Or(res.Header.Get("Content-Type"), "image/jpeg")
	if res.StatusCode != 200 || !strings.HasPrefix(kind, "image/") || strings.Contains(kind, "svg") {
		return nil, errGone
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.Copy(w, io.LimitReader(res.Body, mostLook))
	return nil, nil
}
