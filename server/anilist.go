package main

// AniList knows anime by season, each with a number of its own, so a list tells which one an episode belongs to.
// The list is anibridge-mappings (MIT). It is only fetched for people who connected AniList.

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Variables only so that tests can stand in for them.
var (
	anilistAPI = "https://graphql.anilist.co"
	animeAt    = "https://github.com/anibridge/anibridge-mappings/releases/download/v3/mappings.min.json"
	animeWait  = 700 * time.Millisecond // between changes, because AniList takes 90 a minute at most
)

const animeLasts = 7 * 24 * time.Hour

// animeList is "tvdb_show:267440:s4" to "110277 1-16 1-16;131681 17-28 1-12": the season there, its episodes here, and the same ones there.
type animeList struct {
	mu  sync.Mutex
	has map[string]string
	at  time.Time
}

func (l *animeList) get(ctx context.Context, folder string) (map[string]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.has != nil && time.Since(l.at) < animeLasts {
		return l.has, nil
	}
	file := filepath.Join(folder, "anime.json.gz")
	kept := func() bool {
		raw, err := os.Open(file)
		if err != nil {
			return false
		}
		defer raw.Close()
		about, err := raw.Stat()
		if err != nil {
			return false
		}
		z, err := gzip.NewReader(raw)
		var has map[string]string
		if err != nil || json.NewDecoder(z).Decode(&has) != nil || len(has) == 0 {
			return false
		}
		l.has, l.at = has, about.ModTime()
		return true
	}
	if l.has == nil && kept() && time.Since(l.at) < animeLasts {
		return l.has, nil
	}
	has, err := fetchAnime(ctx)
	if err != nil {
		if l.has != nil { // an old one is better than none
			l.at = time.Now().Add(time.Hour - animeLasts) // and again in an hour
			return l.has, nil
		}
		return nil, err
	}
	l.has, l.at = has, time.Now()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	json.NewEncoder(z).Encode(has)
	z.Close()
	return has, replaceFile(file, out.Bytes())
}

func fetchAnime(ctx context.Context) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", animeAt, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req) // it follows GitHub to where the file is
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, statusError(res.StatusCode)
	}
	in, has := json.NewDecoder(io.LimitReader(res.Body, 64<<20)), map[string]string{}
	if _, err := in.Token(); err != nil {
		return nil, err
	}
	for in.More() { // one at a time, because all of it at once is a lot for a phone
		name, err := in.Token()
		if err != nil {
			return nil, err
		}
		from, _, _ := strings.Cut(fmt.Sprint(name), ":")
		if !slices.Contains([]string{"tmdb_show", "tvdb_show", "tmdb_movie", "tvdb_movie", "imdb_movie"}, from) {
			var skip json.RawMessage
			if err := in.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		var to map[string]map[string]string
		if err := in.Decode(&to); err != nil {
			return nil, err
		}
		var parts []string
		for where, ranges := range to {
			if id, ok := strings.CutPrefix(where, "anilist:"); ok {
				for here, there := range ranges {
					parts = append(parts, id+" "+here+" "+there)
				}
			}
		}
		if len(parts) > 0 {
			slices.Sort(parts)
			has[fmt.Sprint(name)] = strings.Join(parts, ";")
		}
	}
	if len(has) == 0 {
		return nil, errors.New("the list of anime is empty")
	}
	return has, nil
}

// there gives the number an episode has on AniList, or 0 if it isn't in this part or not complete yet.
func there(episode int, here, to string) int {
	span := func(s string) (from, until int, ok bool) {
		a, b, more := strings.Cut(s, "-")
		from, err := strconv.Atoi(a)
		if err != nil || from < 0 {
			return 0, 0, false
		}
		if !more {
			return from, from, true
		}
		if b == "" {
			return from, 0, true // to the end
		}
		until, err = strconv.Atoi(b)
		return from, until, err == nil && until >= from
	}
	to, ratio, _ := strings.Cut(to, "|")
	a, b, ok := span(here)
	c, d, fine := span(to)
	if !ok || !fine || episode < a || b > 0 && episode > b {
		return 0
	}
	n := episode - a + 1
	if ratio != "" { // one is split or joined there, as with double episodes
		if b == 0 || d == 0 {
			return 0
		}
		if n = n * (d - c + 1) / (b - a + 1); n == 0 {
			return 0
		}
	}
	if n += c - 1; d > 0 {
		n = min(n, d)
	}
	return n
}

type animeSeason struct {
	id  int
	eps []int // as numbered there
}

// animeOf finds the seasons on AniList that someone's title is about. TVDB goes first, because most libraries are numbered like it.
func animeOf(list map[string]string, t seenTitle) (out []animeSeason) {
	ids := slices.Clone(t.ids)
	slices.SortStableFunc(ids, func(a, b string) int {
		first := func(s string) int { return cmp.Or(map[bool]int{strings.HasPrefix(s, "tvdb:"): 1}[true], 2) }
		return first(a) - first(b)
	})
	look := func(key string, episode int) bool {
		found := false
		for part := range strings.SplitSeq(list[key], ";") {
			f := strings.Fields(part)
			if len(f) != 3 {
				continue
			}
			id, err := strconv.Atoi(f[0])
			n := there(episode, f[1], f[2])
			if err != nil || n == 0 {
				continue
			}
			found = true
			at := slices.IndexFunc(out, func(s animeSeason) bool { return s.id == id })
			if at < 0 {
				at, out = len(out), append(out, animeSeason{id: id})
			}
			if !slices.Contains(out[at].eps, n) {
				out[at].eps = append(out[at].eps, n)
			}
		}
		return found
	}
	eps := t.eps
	if t.kind == "movie" {
		eps = []episode{{0, 1}}
	}
	for _, e := range eps {
		for _, id := range ids {
			from, n, _ := strings.Cut(id, ":")
			key := from + "_" + t.kind + ":" + n
			if t.kind == "show" {
				key += ":s" + strconv.Itoa(e.season)
			}
			if look(key, e.episode) {
				break
			}
		}
	}
	return out
}

func (a *App) tellAniList(ctx context.Context, c *Connection, what string, stars float64, titles []seenTitle) error {
	list, err := a.anime.get(ctx, env("DATA_DIR", "data"))
	if list == nil {
		return err
	}
	var problems []error
	for _, t := range titles {
		if t.kind == "show" && len(t.eps) == 0 { // stars and the watchlist are about the whole show
			for season := range 60 {
				t.eps = append(t.eps, episode{season + 1, 1})
			}
		}
		seasons := animeOf(list, t)
		switch {
		case len(seasons) == 0:
			continue
		case what == "rate" && len(seasons) > 1:
			continue // there, every season has stars of its own
		case what == "save" || what == "unsave":
			seasons = seasons[:1]
		}
		for n, s := range seasons {
			if n > 0 {
				time.Sleep(animeWait)
			}
			if err := again(ctx, func() error { return a.changeAniList(ctx, c, what, stars, s) }); err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

func (a *App) changeAniList(ctx context.Context, c *Connection, what string, stars float64, s animeSeason) error {
	var now struct {
		Media struct {
			Episodes       int
			MediaListEntry *struct {
				ID, Progress int
				Status       string
			}
		}
	}
	if err := a.askAniList(ctx, c, `query($id:Int){Media(id:$id){episodes mediaListEntry{id status progress}}}`, object{"id": s.id}, &now); err != nil {
		return err
	}
	has, set := now.Media.MediaListEntry, object{"id": s.id}
	switch what {
	case "watched":
		to := slices.Max(s.eps)
		if has != nil && (has.Progress >= to || has.Status == "COMPLETED") { // never back, also when someone watches it again
			return nil
		}
		set["progress"], set["status"] = to, "CURRENT"
		if now.Media.Episodes > 0 && to >= now.Media.Episodes {
			set["status"] = "COMPLETED"
		} else if has != nil && has.Status == "REPEATING" {
			set["status"] = has.Status
		}
	case "unwatched":
		to := slices.Min(s.eps) - 1
		if has == nil || has.Progress <= to || slices.Max(s.eps) < has.Progress { // AniList only counts, so one in the middle can't be taken out
			return nil
		}
		set["progress"], set["status"] = to, "CURRENT"
		if to == 0 {
			set["status"] = "PLANNING"
		}
	case "rate":
		set["score"] = max(0, min(100, int(stars*20+.5))) // 0 takes them away
		if has == nil && stars <= 0 {
			return nil
		}
	case "save":
		if has != nil {
			return nil
		}
		set["status"] = "PLANNING"
	case "unsave":
		if has == nil || has.Status != "PLANNING" { // what they have begun stays
			return nil
		}
		return a.askAniList(ctx, c, `mutation($id:Int){DeleteMediaListEntry(id:$id){deleted}}`, object{"id": has.ID}, nil)
	default:
		return nil
	}
	return a.askAniList(ctx, c, `mutation($id:Int,$status:MediaListStatus,$progress:Int,$score:Int){SaveMediaListEntry(mediaId:$id,status:$status,progress:$progress,scoreRaw:$score){id}}`, set, nil)
}

func (a *App) askAniList(ctx context.Context, c *Connection, query string, with object, out any) error {
	var k trackerKey
	if json.Unmarshal([]byte(c.Token), &k) != nil || k.Access == "" {
		return statusError(401)
	}
	var got struct {
		Data   json.RawMessage
		Errors []struct{ Status int }
	}
	err := fetch(ctx, anywhere, "POST", c.URL, http.Header{"Authorization": {"Bearer " + k.Access}}, object{"query": query, "variables": with}, &got)
	if err == nil && len(got.Errors) > 0 {
		err = statusError(cmp.Or(got.Errors[0].Status, 400))
	}
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(got.Data, out)
}
