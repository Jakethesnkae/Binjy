package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// inApp is Mizly inside an app, with these servers.
func inApp(t *testing.T, servers ...object) (*App, *world, func(status int, path string, body any) string) {
	a, call, _ := openProfiles(t, t.TempDir())
	for _, s := range servers {
		a.local.ask("POST", "connections", "", object{"add": s}, nil)
	}
	a.visitors.forget("")
	return a, nil, call
}

func TestAges(t *testing.T) {
	for rated, want := range map[string]int{"PG-13": 13, "TV-MA": 17, "tv-y7": 7, "G": 0, "de/12": 12, "FSK 6": 6, "DE-16": 16, "gb/U": 0, "gb/12A": 12, "au/MA15+": 15, "R 18+": 18, "7+": 7,
		"br/L": 0, "": -1, "NR": -1, "Not Rated": -1, "whatever": -1, "R": 17, "TV-14": 14, "NC-17": 18, "16": 16} {
		if got := ageOf(rated); got != want {
			t.Errorf("%q: %d, not %d", rated, got, want)
		}
	}
}

func TestKids(t *testing.T) {
	title := func(id, kind, rated string) string {
		return fmt.Sprintf(`{"Id":%q,"Type":%q,"Name":"Title %s","OfficialRating":%q,"MediaSources":[{"Id":%q}],"RemoteTrailers":[{"Url":"https://youtu.be/abcdefghijk"}]}`, id, kind, id, rated, id)
	}
	all := []string{title("g1", "Movie", "G"), title("r1", "Movie", "R"), title("n1", "Movie", ""), `{"Id":"e1","Type":"Episode","Name":"One","SeriesName":"Nice","SeriesId":"s1"}`, `{"Id":"e2","Type":"Episode","Name":"Two","SeriesName":"Grim","SeriesId":"s2"}`}
	shows := []string{title("s1", "Series", "TV-Y"), title("s2", "Series", "TV-MA")}
	played := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Episodes"):
			io.WriteString(w, `{"Items":[]}`)
		case r.URL.Path == "/UserViews":
			io.WriteString(w, `{"Items":[{"Id":"lib","Name":"Movies","CollectionType":"movies"}]}`)
		case strings.HasSuffix(r.URL.Path, "/PlaybackInfo"):
			played++
			io.WriteString(w, `{"PlaySessionId":"p","MediaSources":[{"Id":"g1","SupportsDirectPlay":true}]}`)
		case r.URL.Path == "/Items" || r.URL.Path == "/UserItems/Resume":
			ids := r.URL.Query().Get("Ids")
			out := slices.DeleteFunc(slices.Concat(all, shows), func(one string) bool {
				var i embyItem
				json.Unmarshal([]byte(one), &i)
				return ids != "" && !slices.Contains(strings.Split(ids, ","), i.ID) || ids == "" && i.Type == "Series"
			})
			io.WriteString(w, `{"Items":[`+strings.Join(out, ",")+`]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	a, _, call := inApp(t, object{"type": "jellyfin", "name": "Den", "url": server.URL, "token": "t", "userId": "u"}, object{"type": "seerr", "name": "Seerr", "url": "http://seerr", "token": "t"})
	parent := a.local.has.ID
	den := a.local.has.Connections[0].ID
	if got := call(200, "/api/search?q=t", nil); !strings.Contains(got, "Title r1") {
		t.Error(got)
	}
	if got := call(200, "/api/item?server="+den+"&id=r1", nil); !strings.Contains(got, `"trailer":{"url":"https://www.youtube.com/watch?v=abcdefghijk"}`) {
		t.Error(got)
	}
	kept := a.local.has.Connections
	call(200, "/api/profiles/add", object{"name": "Kid"})
	a.local.has.Connections = kept
	kid := a.local.has.ID
	call(400, "/api/profiles/kids", object{"age": 7})
	call(400, "/api/profiles/kids", object{"age": 99, "pin": "1234"})
	call(200, "/api/profiles/kids", object{"age": 7, "pin": "1234"})
	for _, path := range []string{"/api/search?q=t", "/api/home", "/api/library?server=" + den + "&id=lib&kind=movie"} {
		got := call(200, path, nil)
		if !strings.Contains(got, "Title g1") || !strings.Contains(got, `"id":"e1"`) || strings.Contains(got, "Title r1") || strings.Contains(got, "Title n1") || strings.Contains(got, `"id":"e2"`) {
			t.Errorf("%s: %s", path, got)
		}
	}
	if got := call(200, "/api/library?server="+den+"&id=lib&kind=movie", nil); !strings.Contains(got, `"next":5`) {
		t.Error("the next page has to start after what was read: " + got)
	}
	if got := call(200, "/api/item?server="+den+"&id=g1", nil); strings.Contains(got, "youtube") {
		t.Error("a trailer says nothing about who it's for: " + got)
	}
	call(200, "/api/item?server="+den+"&id=e1", nil)
	call(200, "/api/play", object{"server": den, "id": "g1"})
	for _, id := range []string{"r1", "n1", "e2", "s2"} {
		call(400, "/api/item?server="+den+"&id="+id, nil)
		call(400, "/api/play", object{"server": den, "id": id})
	}
	if played != 1 {
		t.Error("asked the server to play", played)
	}
	// None of the ways out work without the PIN.
	call(400, "/api/connect", object{"type": "jellyfin"})
	call(400, "/api/connections", object{"remove": den})
	call(400, "/api/calendar", object{"address": "x"})
	call(400, "/api/seerr/find?q=x", nil)
	call(400, "/api/watchlist", nil)
	call(400, "/api/room/new", object{"server": den, "id": "r1"})
	call(400, "/api/profiles/add", object{"name": "Me"})
	call(400, "/api/profiles/edit", object{"name": "Me"})
	call(400, "/api/profiles/remove", object{"id": kid})
	call(400, "/api/profiles/open", object{"id": parent})
	call(400, "/api/profiles/open", object{"id": parent, "pin": "4321"})
	call(400, "/api/profiles/kids", object{"age": 0, "pin": "4321"})
	a.local.locked = true // the next start
	a.visitors.forget("")
	if got := call(200, "/api/profiles", nil); strings.Count(got, `"parent":true`) != 2 || strings.Contains(got, "seerr") {
		t.Error(got)
	}
	call(400, "/api/profiles/open", object{"id": parent})
	call(400, "/api/profiles/remove", object{"id": kid})
	a.local.has.Wrong = 0
	call(200, "/api/profiles/open", object{"id": kid})
	call(200, "/api/profiles/open", object{"id": parent, "pin": "1234"})
	if got := call(200, "/api/search?q=t", nil); !strings.Contains(got, "Title r1") {
		t.Error(got)
	}
	call(200, "/api/profiles/open", object{"id": kid})
	call(200, "/api/profiles/kids", object{"age": 0, "pin": "1234"})
	call(200, "/api/profiles/open", object{"id": parent}) // nobody to keep in any more
	if a.local.has.Parent != nil {
		t.Error("the PIN stays without a child")
	}
}

func TestLooks(t *testing.T) {
	var asked []string
	kind := "image/jpeg"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		switch {
		case strings.HasPrefix(r.URL.Path, "/library/parts/"), strings.HasPrefix(r.URL.Path, "/Videos/"), strings.Contains(r.URL.Path, "/Images/Thumbnail"):
			w.Header().Set("Content-Type", kind)
			io.WriteString(w, "picture")
		case strings.HasPrefix(r.URL.Path, "/library/metadata/"):
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"type":"movie","ratingKey":"7","duration":60000,"Media":[{"Part":[{"id":5,"key":"/x","indexes":"sd"}]}]}]}}`)
		case strings.HasSuffix(r.URL.Path, "/ThumbnailSet"):
			io.WriteString(w, `{"AspectRatio":2.4,"Thumbnails":[{"PositionTicks":0,"ImageTag":"a"},{"PositionTicks":100000000,"ImageTag":"b"},{"PositionTicks":200000000,"ImageTag":"c"}]}`)
		case r.URL.Path == "/Items":
			io.WriteString(w, `{"Items":[{"Id":"7","MediaSources":[{"Id":"f1"}],"Trickplay":{"f2":{"320":{"Width":320}},"f1":{"640":{"Width":640,"Height":360,"TileWidth":10,"TileHeight":10,"ThumbnailCount":150,"Interval":10000},"320":{"Width":320,"Height":180,"TileWidth":10,"TileHeight":10,"ThumbnailCount":150,"Interval":10000}}}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	a, _, call := inApp(t)
	for _, one := range []struct{ kind, says, look string }{
		{"plex", `{"every":5,"count":13,"wide":1,"high":1,"shape":0}`, "/library/parts/5/indexes/sd/5000"},
		{"jellyfin", `{"every":10,"count":150,"wide":10,"high":10,"shape":1.7777777777777777}`, "/Videos/7/Trickplay/320/1.jpg?mediaSourceId=f1"},
		{"emby", `{"every":10,"count":3,"wide":1,"high":1,"shape":2.4}`, "/Items/7/Images/Thumbnail?PositionTicks=100000000&maxWidth=320&quality=80&tag=b"},
	} {
		a.hub.plays["k"] = &Play{on: adapterFor(Connection{Type: one.kind, URL: server.URL, Token: "t", UserID: "u", Trusted: true}), item: "7", Device: "d", used: time.Now()}
		if got := strings.TrimSpace(call(200, "/play/k/-/looks", nil)); got != one.says {
			t.Error(one.kind, got)
		}
		if got := call(200, "/play/k/-/look/1", nil); got != "picture" || asked[len(asked)-1] != one.look {
			t.Error(one.kind, got, asked)
		}
		call(404, "/play/k/-/look/99", nil)
		call(404, "/play/k/-/look/-1", nil)
	}
	kind = "text/html"
	call(404, "/play/k/-/look/2", nil)
	a.hub.plays["k"] = &Play{on: adapterFor(Connection{Type: "jellyfin", URL: server.URL + "/gone", Trusted: true}), item: "7", used: time.Now()}
	if got := call(200, "/play/k/-/looks", nil); !strings.Contains(got, `"every":0`) {
		t.Error(got)
	}
	call(404, "/play/k/-/look/0", nil)
}

func TestScores(t *testing.T) {
	var m plexItem
	json.Unmarshal([]byte(`{"rating":9.1,"audienceRating":8.2,"ratingImage":"rottentomatoes://image.rating.ripe","audienceRatingImage":"imdb://image.rating"}`), &m)
	if got := fmt.Sprint(m.scores()); got != "[{Rotten Tomatoes 91%} {IMDb 8.2}]" {
		t.Error(got)
	}
	json.Unmarshal([]byte(`{"rating":9.1,"Rating":[{"image":"imdb://image.rating","type":"audience","value":7.9},{"image":"rottentomatoes://image.rating.upright","type":"audience","value":9.4},{"image":"themoviedb://image.rating","type":"audience","value":7.7},{"image":"x://y","value":3}]}`), &m)
	if got := fmt.Sprint(m.scores()); got != "[{IMDb 7.9} {RT audience 94%} {TMDB 7.7}]" {
		t.Error(got)
	}
	for address, want := range map[string]bool{"https://www.youtube.com/watch?v=abcdefghijk": true, "http://youtu.be/abcdefghijk?t=3": true, "https://evil.com/watch?v=abcdefghijk": false, "javascript://youtube.com/watch?v=abcdefghijk": false, "https://www.youtube.com.evil.com/watch?v=abcdefghijk": false} {
		if (onYouTube(address) != nil) != want {
			t.Error(address)
		}
	}
}

func TestCalendar(t *testing.T) {
	name, today := "Sonarr", time.Now().UTC()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			if r.Header.Get("X-Api-Key") != "" {
				t.Error("the key went out before anyone knew who's there")
			}
			io.WriteString(w, `{"status":"OK"}`)
			return
		}
		if r.Header.Get("X-Api-Key") != "secret" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/api/v3/system/status":
			io.WriteString(w, `{"appName":"`+name+`"}`)
		case name == "Sonarr":
			fmt.Fprintf(w, `[{"title":"Pilot","seasonNumber":1,"episodeNumber":2,"airDateUtc":%q,"hasFile":true,"series":{"title":"Nice","tmdbId":3,"images":[{"coverType":"poster","remoteUrl":"https://evil.com/x.jpg"},{"coverType":"poster","remoteUrl":"https://artworks.thetvdb.com/p.jpg"}]}}]`, today.Format(time.RFC3339))
		default:
			fmt.Fprintf(w, `[{"title":"Film","year":2027,"tmdbId":9,"inCinemas":"2020-01-01T00:00:00Z","digitalRelease":%q,"images":[]}]`, today.AddDate(0, 0, 3).Format(time.RFC3339))
		}
	}))
	defer server.Close()
	a, _, call := inApp(t)
	at := strings.TrimPrefix(server.URL, "http://")
	call(400, "/api/calendar", object{"address": at, "key": "wrong"})
	call(200, "/api/calendar", object{"address": at, "key": " secret "})
	if got := call(200, "/api/calendar", nil); !strings.Contains(got, `"title":"Nice","sub":"Pilot","code":"S1 E2"`) || !strings.Contains(got, `"poster":"https://artworks.thetvdb.com/p.jpg"`) || !strings.Contains(got, `"here":true`) || strings.Contains(got, "secret") || strings.Contains(got, server.URL) {
		t.Error(got)
	}
	if got := call(200, "/api/home", nil); !strings.Contains(got, `"servers":0`) {
		t.Error("Sonarr isn't a media server: " + got)
	}
	name = "Radarr"
	a.local.has.Connections = nil
	call(200, "/api/calendar", object{"address": at, "key": "secret"})
	if got := call(200, "/api/calendar", nil); strings.Count(got, `"title":"Film"`) != 1 || !strings.Contains(got, `"how":"digital"`) || !strings.Contains(got, today.AddDate(0, 0, 3).Format(time.DateOnly)) {
		t.Error(got)
	}
	name = "Prowlarr"
	call(400, "/api/calendar", object{"address": at, "key": "secret"})
}

func TestSharp(t *testing.T) {
	for want, size := range map[string][2]int{"4K": {3840, 1600}, "1080p": {1920, 800}, "720p": {960, 720}, "SD": {640, 480}, "": {0, 0}} {
		if got := sharp(size[0], size[1]); got != want {
			t.Errorf("%v is %q, not %q", size, got, want)
		}
	}
}
