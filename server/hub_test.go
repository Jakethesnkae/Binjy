package main

// Runs the real routes against fake media servers and a fake sign-in service.

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

const token = "tok-secret"

var video = bytes.Repeat([]byte("0123456789abcdef"), 640)

const jfItem = `{"Id":"e1","Type":"Episode","Name":"Pilot","SeriesName":"Show","SeriesId":"s1","ParentIndexNumber":1,"IndexNumber":2,"RunTimeTicks":200,"UserData":{"PlayedPercentage":50,"PlaybackPositionTicks":70000000},
"MediaSources":[{"Id":"e1","DefaultAudioStreamIndex":1,"MediaStreams":[{"Type":"Audio","Index":1,"DisplayTitle":"Japanese"},{"Type":"Subtitle","Index":3,"Language":"eng","DisplayTitle":"English"}]}]}`

func plexFilm(id, container string) string { return plexVideo(id, container, "h264", 8, 9000) }
func plexVideo(id, container, codec string, depth, bitrate int) string {
	return fmt.Sprintf(`{"type":"movie","ratingKey":"%s","title":"Film","year":1999,"viewOffset":25000,"duration":100000,"Media":[{"container":"%s","videoCodec":"%s","audioCodec":"aac","bitrate":%d,
"Part":[{"id":5,"key":"/library/parts/5/1/file.%s","Stream":[{"streamType":1,"id":10,"index":0,"codec":"%s","bitDepth":%d},{"streamType":2,"id":11,"index":1,"codec":"aac","displayTitle":"English","selected":true},
{"streamType":2,"id":14,"index":2,"codec":"ac3","displayTitle":"Japanese"},{"streamType":3,"id":12,"index":3,"codec":"pgs","displayTitle":"English signs"},{"streamType":3,"id":13,"index":2,"codec":"ass","displayTitle":"English"},
{"streamType":3,"id":15,"codec":"srt","key":"/library/streams/15","displayTitle":"English file"}]}]}]}`, id, container, codec, bitrate, container, codec, depth)
}
func plexBox(kind, inner string) string { return `{"MediaContainer":{"` + kind + `":[` + inner + `]}}` }

func jellyfin() map[string]string {
	return map[string]string{
		"/UserViews":                `{"Items":[{"Name":"Anime","Id":"lib1","CollectionType":"tvshows"},{"Name":"Music","Id":"m","CollectionType":"music"}]}`,
		"/Users/u1/Views":           `{"Items":[{"Name":"Anime","Id":"lib1","CollectionType":"tvshows"}]}`,
		"/UserItems/Resume":         `{"Items":[]}`,
		"/Users/u1/Items/Resume":    `{"Items":[` + jfItem + `]}`,
		"/Sessions":                 `[{"UserName":"ann","Client":"Web","NowPlayingItem":` + jfItem + `,"PlayState":{"PositionTicks":50,"IsPaused":true}},{"UserName":"idle"}]`,
		"/Items":                    `{"Items":[` + jfItem + `]}`,
		"/Items/e1/Images/Primary":  "poster",
		"/Items/e1/Images/Backdrop": "wide",
		"/Items/e1/PlaybackInfo":    `{"PlaySessionId":"ps","MediaSources":[{"Id":"e1","TranscodingUrl":"/videos/e-1/master.m3u8?ApiKey=` + token + `"}]}`,
		"/videos/e-1/master.m3u8":   "#EXTM3U\n#EXT-X-MAP:URI=\"/videos/e-1/init.mp4\"\nmain.m3u8?ApiKey=" + token + "\n/videos/e-1/abs.m3u8\n",
		"/videos/e-1/hls1/0.ts":     string(video),
		"/Videos/ActiveEncodings":   "",
	}
}

func plexRoutes() map[string]string {
	return map[string]string{
		"/library/sections/all":       plexBox("Directory", `{"key":"1","title":"Movies","type":"movie"},{"key":"2","title":"Photos","type":"photo"}`),
		"/status/sessions":            `{"MediaContainer":{"size":0}}`,
		"/library/sections/1/all":     plexBox("Metadata", plexFilm("7", "mp4")),
		"/library/metadata/7":         plexBox("Metadata", plexFilm("7", "mp4")),
		"/library/metadata/8":         plexBox("Metadata", plexFilm("8", "mkv")),
		"/library/metadata/20":        plexBox("Metadata", plexVideo("20", "mkv", "hevc", 10, 9000)),
		"/library/metadata/21":        plexBox("Metadata", plexVideo("21", "mkv", "h264", 10, 9000)),
		"/library/metadata/22":        plexBox("Metadata", plexVideo("22", "mkv", "hevc", 8, 60000)),
		"/library/streams/15":         "1\n00:00:01,000 --> 00:00:02,000\nFrom a file\n\n",
		"/hubs/search":                plexBox("Hub", `{"type":"movie","Metadata":[`+plexFilm("7", "mp4")+`]}`),
		"/hubs/continueWatching":      plexBox("Hub", `{"title":"Continue Watching","Metadata":[{"type":"episode","ratingKey":"9","title":"Pilot","grandparentTitle":"Show","grandparentRatingKey":"3","parentIndex":1,"index":2}]}`),
		"/hubs/promoted":              plexBox("Hub", `{"title":"Weiterschauen","hubIdentifier":"home.continue","Metadata":[`+plexFilm("7", "mp4")+`]},{"title":"Holiday List","Metadata":[`+plexFilm("7", "mp4")+`]},{"title":"Songs","Metadata":[{"type":"album","ratingKey":"4"}]},{"title":"New Seasons","Metadata":[{"type":"season","ratingKey":"5","parentRatingKey":"3","title":"Season 1","parentTitle":"Show"}]}`),
		"/library/parts/5":            "",
		"/library/parts/5/1/file.mp4": string(video),
		plexTranscode + "decision":    `{"MediaContainer":{"generalDecisionCode":1001}}`,
		plexTranscode + "start.m3u8":  "#EXTM3U\n",
		plexTranscode + "ping":        "",
		plexTranscode + "stop":        "",
	}
}

type world struct {
	t          *testing.T
	base, silo string
	plex       map[string]string
	mu         sync.Mutex
	seen       []*url.URL
	saved      []Connection
	allowed    map[string]bool // Plex sessions that may read the file as it is
	refuse     bool
}

func (w *world) fake(routes map[string]string, header string) string {
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.seen = append(w.seen, r.URL)
		body, ok := routes[r.URL.Path]
		// Like Plex 1.43: a file only for a session that asked, under the same name.
		q := r.URL.Query()
		session := cmp.Or(q.Get("X-Plex-Session-Identifier"), r.Header.Get("X-Plex-Session-Identifier"))
		if r.URL.Path == plexTranscode+"decision" && q.Get("directPlay") == "1" {
			body = `{"MediaContainer":{"generalDecisionCode":2000,"generalDecisionText":"Not enough bandwidth"}}`
			if !w.refuse {
				w.allowed[session], body = true, `{"MediaContainer":{"generalDecisionCode":1000}}`
			}
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/library/parts/5/1/") && !w.allowed[session]:
			rw.WriteHeader(503)
		case !strings.Contains(r.Header.Get(header), token):
			rw.WriteHeader(401)
		case !ok:
			rw.WriteHeader(404)
		default:
			if strings.Contains(r.URL.Path, "Images") {
				rw.Header().Set("Content-Type", "image/jpeg")
			} else {
				rw.Header().Set("Content-Type", "video/mp4")
			}
			http.ServeContent(rw, r, "", time.Time{}, strings.NewReader(body))
		}
	}))
	w.t.Cleanup(s.Close)
	return s.URL
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, plex: plexRoutes(), allowed: map[string]bool{}}
	thief := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect followed, headers sent: %v", r.Header)
	}))
	redirect := httptest.NewServer(http.RedirectHandler(thief.URL, 302))
	silo := w.fake(jellyfin(), "Authorization")
	owned := []Connection{
		{"P", "plex", "P", w.fake(w.plex, "X-Plex-Token"), token, "", true, false, nil, "", nil, "", nil},
		{"J", "jellyfin", "J", w.fake(jellyfin(), "Authorization"), token, "u1", true, false, nil, "", nil, "", nil},
		{"E", "emby", "E", w.fake(jellyfin(), "X-Emby-Token"), token, "u1", true, false, nil, "", nil, "", nil},
		{"S", "silo", "S", silo, token, "u1", true, false, nil, "", nil, "", nil},
		{"D", "plex", "down", "http://127.0.0.1:9", token, "", true, false, nil, "", nil, "", nil},
		{"R", "jellyfin", "redir", redirect.URL, token, "u1", true, false, nil, "", nil, "", nil}}
	auth := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("who")
		internal := strings.HasPrefix(r.URL.Path, "/internal/")
		switch {
		case internal && r.Header.Get("X-Internal-Key") != "key":
			t.Error("internal route called without the key")
		case r.URL.Path == "/internal/connections" && r.Method == "POST":
			var d struct{ Add *Connection }
			json.NewDecoder(r.Body).Decode(&d)
			if d.Add != nil {
				w.saved = append(w.saved, *d.Add)
			}
			io.WriteString(rw, `{"data":{}}`)
		case internal && r.URL.Path != "/internal/session":
			io.WriteString(rw, `{"data":{"people":[]}}`)
		case !internal:
			fmt.Fprintf(rw, `{"path":%q,"ip":%q,"key":%q}`, r.URL.Path, r.Header.Get("X-Client-Ip"), r.Header.Get("X-Internal-Key"))
		case c != nil && c.Value == "owner" || c != nil && c.Value == "member":
			json.NewEncoder(rw).Encode(object{"id": c.Value, "role": c.Value, "connections": owned, "ownerUrls": []string{silo}})
		case c != nil && c.Value == "newcomer":
			json.NewEncoder(rw).Encode(object{"id": c.Value, "role": "member", "ownerUrls": []string{silo}})
		default:
			io.WriteString(rw, "null")
		}
	}))
	w.silo = silo
	at, _ := url.Parse(auth.URL)
	app := httptest.NewServer((&App{hub: newHub(), auth: at, key: "key", pins: map[string]*plexPin{}}).routes())
	w.base = app.URL
	t.Cleanup(func() { app.Close(); auth.Close(); redirect.Close(); thief.Close() })
	return w
}

// call sends a request as who ("" for someone not signed in), checks the status, and checks that no token gets out.
func (w *world) call(who string, status int, path string, body any, headers ...string) []byte {
	w.t.Helper()
	method, reader := "GET", io.Reader(nil)
	if body != nil {
		raw, _ := json.Marshal(body)
		method, reader = "POST", bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, w.base+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if who != "" {
		req.Header.Set("Cookie", "who="+who)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != status {
		w.t.Errorf("%s %s as %q: %d, expected %d: %.200s", method, path, who, res.StatusCode, status, raw)
	}
	if bytes.Contains(raw, []byte(token)) {
		w.t.Errorf("token leaked by %s", path)
	}
	return raw
}

func (w *world) json(who, path string, body, out any) {
	w.t.Helper()
	if err := json.Unmarshal(w.call(who, 200, path, body), out); err != nil {
		w.t.Fatal(path, err)
	}
}

func TestWhoMayDoWhat(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"/api/home", "/api/library?server=P&id=1&kind=movie", "/api/item?server=P&id=7", "/api/search?q=a", "/api/activity", "/api/people", "/api/settings", "/api/prefs", "/api/connections", "/api/connect/plex/x", "/poster?server=J&id=e1"} {
		w.call("", 401, p, nil)
		w.call("stranger", 401, p, nil)
	}
	for _, p := range []string{"/api/play", "/api/room/new", "/api/room/pick"} {
		w.call("", 401, p, object{"server": "P", "id": "7"})
	}
	w.call("", 401, "/api/people", object{"invite": "x"})
	for _, p := range []string{"/api/activity", "/api/people", "/api/settings", "/api/admin"} {
		w.call("member", 403, p, nil)
		w.call("owner", 200, p, nil)
	}
	w.call("member", 403, "/api/people", object{"invite": "x"})
	w.call("", 404, "/internal/people", nil) // the sign-in service's own routes are not reachable
	w.call("", 404, "/internal/session", nil)
	if got := string(w.call("", 200, "/api/auth/x", nil, "X-Client-Ip", "6.6.6.6", "X-Forwarded-For", "6.6.6.6")); !strings.Contains(got, `"ip":"127.0.0.1"`) {
		t.Error("a caller chose its own address for rate limits: ", got)
	}
	w.call("newcomer", 400, "/api/item?server=P&id=7", nil) // someone else's server
	w.call("newcomer", 400, "/api/play", object{"server": "P", "id": "7"})
	w.call("newcomer", 200, "/api/connections", object{"add": object{"type": "plex", "url": "http://127.0.0.1"}})
	if len(w.saved) > 0 {
		t.Error("a server was added without being checked")
	}
	w.call("owner", 400, "/api/settings", object{"address": "https://typo.example"})
	w.call("owner", 200, "/api/settings", object{"address": w.base})
	w.call("", 200, "/", nil)
}

func TestBrowsing(t *testing.T) {
	w := newWorld(t)
	var home struct {
		Libraries []Library
		Rows      []Row
		Errors    []Problem
	}
	w.json("member", "/api/home", nil, &home)
	var rows, failed []string
	for _, r := range home.Rows {
		rows = append(rows, r.ServerName+" "+r.Title)
	}
	for _, e := range home.Errors {
		failed = append(failed, e.Server)
	}
	if want := []string{"P Continue Watching", "E Continue Watching", "P Holiday List", "P New Seasons", "J Recently Added in Anime", "E Recently Added in Anime", "S Recently Added in Anime"}; !slices.Equal(rows, want) {
		t.Errorf("rows: %v", rows)
	}
	if !slices.Equal(failed, []string{"down", "redir"}) || len(home.Libraries) != 4 {
		t.Errorf("failed %v, libraries %v", failed, home.Libraries)
	}
	if got, want := home.Rows[4].Items[0], (Card{ID: "e1", Kind: "episode", Title: "Show", Sub: "Pilot", Code: "S1 E2", Percent: 50, Poster: "s1", Library: "lib1", Server: "J", ServerName: "J"}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if home.Rows[3].Items[0].ID != "3" || home.Rows[2].Items[0].Percent != 25 {
		t.Error("a season must open its show, and progress must show")
	}
	w.mu.Lock()
	delete(w.plex, "/hubs/continueWatching")
	delete(w.plex, "/hubs/promoted")
	w.mu.Unlock()
	w.json("member", "/api/home", nil, &home)
	if home.Rows[1].Title != "Recently Added in Movies" {
		t.Error("older Plex servers must fall back to recently added")
	}
	var item Item
	w.json("member", "/api/item?server=J&id=e1", nil, &item)
	if !item.Audio[0].Default || item.Subs[0] != (Track{ID: "3", Label: "English", Lang: "eng"}) || item.Episodes == nil || item.Resume != 7 || item.Length != 0.00002 {
		t.Errorf("%+v", item)
	}
	var list struct{ Items []Watching }
	w.json("member", "/api/search?q=film", nil, &list)
	if len(list.Items) != 4 {
		t.Error("search found", len(list.Items))
	}
	w.json("member", "/api/search?q=film&server=P", nil, &list)
	if len(list.Items) != 1 || list.Items[0].Server != "P" {
		t.Errorf("a search on one server found %+v", list.Items)
	}
	w.json("owner", "/api/activity", nil, &list)
	if len(list.Items) != 3 || list.Items[0].Percent != 25 || !list.Items[0].Paused || list.Items[2].User != "ann" {
		t.Errorf("%+v", list.Items)
	}
	sum := sha256.Sum256([]byte("poster"))
	w.call("member", 304, "/poster?server=J&id=e1", nil, "If-None-Match", `"`+hex.EncodeToString(sum[:])[:17]+`"`) // the browser already has it
	if string(w.call("member", 200, "/poster?server=J&id=e1", nil)) != "poster" || string(w.call("member", 200, "/poster?server=J&id=e1&size=wide", nil)) != "wide" {
		t.Error("wrong picture")
	}
	for _, bad := range []string{"server=J&id=../x", "server=J&id=a%2Fb", "server=J&id=a%3Fb", "server=X&id=1", "server=J&id="} {
		w.call("member", 400, "/poster?"+bad, nil)
	}
}

type started struct {
	Play, URL string
	HLS       bool
}

func TestPlaying(t *testing.T) {
	w := newWorld(t)
	var p started
	w.json("member", "/api/play", object{"server": "P", "id": "7"}, &p)
	if got := w.call("", 206, p.URL, nil, "Range", "bytes=5-9"); p.HLS || !bytes.Equal(got, video[5:10]) {
		t.Errorf("an mp4 must be sent as is, with seeking: %q", got)
	}
	w.call("", 404, "/play/"+p.Play+"/library/metadata/7", nil)
	w.json("member", "/api/play", object{"server": "P", "id": "7", "quality": 4000}, &p)
	w.call("", 200, p.URL, nil)
	if q := w.seen[len(w.seen)-1].Query(); !p.HLS || q.Get("maxVideoBitrate") != "4000" || q.Get("videoResolution") != "1280x720" {
		t.Errorf("a file above the chosen quality must be converted down: %v", q)
	}

	w.json("member", "/api/play", object{"server": "P", "id": "8", "sub": "12"}, &p)
	w.call("", 200, p.URL+"?path=/library/metadata/999", nil)
	if q := w.seen[len(w.seen)-1].Query(); !p.HLS || q.Get("path") != "/library/metadata/8" || q.Get("subtitles") != "burn" {
		t.Errorf("a guest pointed a play at another title: %v", q)
	}
	w.call("", 200, "/api/ping/"+p.Play, object{})

	w.json("member", "/api/play", object{"server": "J", "id": "e1", "audio": "1", "sub": "3"}, &p)
	root := "/play/" + p.Play
	list := string(w.call("", 200, p.URL, nil))
	if !strings.Contains(list, `URI="`+root+`/videos/e-1/init.mp4"`) || !strings.Contains(list, "\n"+root+"/videos/e-1/abs.m3u8") {
		t.Error("playlist not rewritten: ", list)
	}
	if !bytes.Equal(w.call("", 200, root+"/videos/e-1/hls1/0.ts", nil), video) {
		t.Error("wrong piece")
	}
	for _, bad := range []string{"/Sessions", "/videos/other/master.m3u8", "/videos/e-1/%2e%2e/%2e%2e/Sessions", "/videos/e-1/..%2f..%2fSessions", "/videos/e-1/x%2fy"} {
		w.call("", 404, root+bad, nil)
	}
	w.call("", 200, "/api/stop/"+p.Play, object{})
	w.call("", 404, p.URL, nil)
	w.call("member", 400, "/api/play", object{"server": "J", "id": "../x"})
	w.call("member", 400, "/api/play", object{"server": "J", "id": "e1", "audio": "x"})
}

// How a file reaches the browser decides how fast it starts: as it is, repackaged, or converted.
func TestPlexChoices(t *testing.T) {
	w := newWorld(t)
	modern := []string{"hevc", "hevc-10", "h264-10", "mkv:h264", "ac3"}
	for _, c := range []struct {
		name, id, audio, sub string
		can                  []string
		draw                 bool
		quality              int
		how, cant            string
		subs                 bool
		profile, burn, put   string // parts of the request to Plex
	}{
		{name: "mkv the browser can open", id: "8", can: modern, how: "original"},
		{name: "mkv it can't", id: "8", how: "copy", profile: "container=mpegts&videoCodec=h264&", burn: "none"},
		{name: "subtitles drawn by the browser", id: "8", sub: "13", can: modern, draw: true, how: "original", subs: true},
		{name: "subtitles it can't draw", id: "8", sub: "13", can: modern, how: "convert", burn: "burn", put: "subtitleStreamID=13"},
		{name: "picture subtitles", id: "8", sub: "12", can: modern, draw: true, how: "convert", burn: "burn", put: "subtitleStreamID=12"},
		{name: "another soundtrack", id: "8", audio: "14", can: modern, how: "copy", profile: "aac,mp3,ac3)", put: "audioStreamID=14"},
		{name: "10-bit HEVC it plays", id: "20", can: modern, how: "copy", profile: "container=mp4&videoCodec=h264,hevc&"},
		{name: "10-bit HEVC it doesn't", id: "20", can: []string{"hevc"}, how: "convert", cant: "hevc", profile: "videoCodec=h264&"},
		{name: "10-bit anime it plays", id: "21", can: modern, how: "original"},
		{name: "10-bit anime it doesn't", id: "21", can: []string{"mkv:h264"}, how: "convert", profile: "video.bitDepth&value=8"},
		{name: "huge file as it is", id: "22", can: modern, how: "copy", profile: "h264,hevc"},
		{name: "huge file with a limit", id: "22", can: modern, quality: 8000, how: "convert"},
	} {
		w.mu.Lock()
		w.seen = nil
		w.mu.Unlock()
		var p struct {
			started
			How, Cant string
			Subs      bool
		}
		w.json("member", "/api/play", object{"server": "P", "id": c.id, "audio": c.audio, "sub": c.sub, "can": c.can, "draw": c.draw, "quality": c.quality}, &p)
		var decision, put string
		for _, u := range w.seen {
			if strings.HasSuffix(u.Path, "/decision") && u.Query().Get("directPlay") == "0" {
				q, _ := url.ParseQuery(u.RawQuery)
				decision = q.Get("X-Plex-Client-Profile-Extra")
				if c.burn != "" && q.Get("subtitles") != c.burn {
					t.Errorf("%s: subtitles=%s", c.name, q.Get("subtitles"))
				}
			}
			if u.Path == "/library/parts/5" {
				put = u.RawQuery
			}
		}
		if c.cant != "" && p.Cant != c.cant {
			t.Errorf("%s: the reason is %q", c.name, p.Cant)
		}
		if p.How != c.how || p.Subs != c.subs || p.HLS != (c.how != "original") || !strings.Contains(decision, c.profile) || put != c.put {
			t.Errorf("%s: %+v, profile %q, remembered %q", c.name, p, decision, put)
		}
	}
}

func TestJellyfinProfile(t *testing.T) {
	jelly, emby := EmbyFamily{Connection{Type: "jellyfin"}}, EmbyFamily{Connection{Type: "emby"}}
	text := func(e EmbyFamily, w Want) string { raw, _ := json.Marshal(e.browserProfile(w)); return string(raw) }
	modern := Want{Can: []string{"hevc", "mkv:h264", "opus"}, Draw: true}
	for _, c := range []struct {
		name, got string
		has, not  string
	}{
		{"modern", text(jelly, modern), `"AudioCodec":"aac,mp3,opus","Container":"mkv","Type":"Video","VideoCodec":"h264"`, `"Format":"ass","Method":"Encode"`},
		{"modern pieces", text(jelly, modern), `"VideoCodec":"h264,hevc"`, `"Container":"ts"`},
		{"emby", text(emby, modern), `"Container":"ts"`, `"Container":"mp4","Context"`},
		{"plain", text(jelly, Want{}), `"Format":"ass","Method":"Encode"`, "hevc,"},
		{"limited", text(jelly, Want{Kbps: 4000}), `"MaxStreamingBitrate":4000000`, "mkv"},
	} {
		if !strings.Contains(c.got, c.has) || strings.Contains(c.got, c.not) {
			t.Errorf("%s: %s", c.name, c.got)
		}
	}
}

func TestSubtitles(t *testing.T) {
	if !canExtract {
		t.Skip("needs ffmpeg")
	}
	w := newWorld(t)
	dir := t.TempDir()
	os.WriteFile(dir+"/s.ass", []byte("[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize\nStyle: Sign,My Font,40\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:00.10,0:00:00.90,Sign,,0,0,0,,{\\pos(1,2)}Hello\n"), 0o600)
	os.WriteFile(dir+"/f.ttf", append([]byte("\x00\x01\x00\x00"), "font bytes"...), 0o600)
	os.WriteFile(dir+"/cover.txt", []byte("not a font"), 0o600)
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=s=64x64:d=1", "-f", "lavfi", "-i", "sine=d=1", "-i", dir+"/s.ass", "-map", "0", "-map", "1", "-map", "2", "-c:v", "libx264", "-c:a", "aac", "-c:s", "ass",
		"-attach", dir+"/cover.txt", "-metadata:s:t:0", "mimetype=text/plain", "-attach", dir+"/f.ttf", "-metadata:s:t:1", "mimetype=font/ttf", "-metadata:s:t:1", "filename=../../escape.ttf", dir+"/v.mkv").CombinedOutput()
	if err != nil {
		t.Fatal(string(out))
	}
	file, _ := os.ReadFile(dir + "/v.mkv")
	w.mu.Lock()
	w.plex["/library/parts/5/1/file.mkv"] = string(file)
	w.mu.Unlock()
	play := func(sub string) string {
		var p started
		w.json("member", "/api/play", object{"server": "P", "id": "8", "sub": sub, "can": []string{"mkv:h264"}, "draw": true}, &p)
		return "/play/" + p.Play + "/-/"
	}
	inside := play("13")
	if got := string(w.call("", 200, inside+"subs", nil)); !strings.Contains(got, "{\\pos(1,2)}Hello") || !strings.Contains(got, "Style: Sign,My Font") {
		t.Errorf("styling lost: %s", got)
	}
	var fonts []int
	w.json("", inside+"fonts", nil, &fonts)
	if !slices.Equal(fonts, []int{1}) {
		t.Errorf("only real fonts count: %v", fonts)
	}
	if got := w.call("", 200, inside+"font/1", nil); !strings.HasSuffix(string(got), "font bytes") {
		t.Errorf("%q", got)
	}
	for _, bad := range []string{"font/0", "font/9", "font/-1", "font/x"} {
		w.call("", 404, inside+bad, nil)
	}
	if got := string(w.call("", 200, play("15")+"subs", nil)); !strings.Contains(got, "From a file") || !strings.Contains(got, "[Events]") {
		t.Errorf("a plain subtitle file must arrive in the same format: %s", got)
	}
	w.mu.Lock()
	w.plex["/library/parts/5/1/file.mkv"] = "not a video"
	w.mu.Unlock()
	w2 := play("12") // picture subtitles are burned in, so there is nothing to draw
	w.call("", 404, w2+"subs", nil)
}

type seenRoom struct {
	Now, At                                   int64
	Title                                     string
	Started, Playing, Waiting, Everyone, Host bool
	Take, Step                                int
	Pos                                       float64
	Missing                                   []string
	People                                    []struct {
		Name             string
		Host, Ready, You bool
	}
	Next *struct{ Title string }
}

// join opens a member's connection and returns the room as it arrives.
func (w *world) join(room, id, name, host string) (updates chan seenRoom, leave func()) {
	raw, _ := json.Marshal(object{"room": room, "member": id, "name": name, "host": host})
	ctx, leave := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", w.base+"/api/room/events", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "who=newcomer")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		w.t.Fatal("join: ", err, res)
	}
	updates = make(chan seenRoom, 100)
	go func() {
		defer res.Body.Close()
		for lines := json.NewDecoder(res.Body); ; {
			var r seenRoom
			if lines.Decode(&r) != nil {
				return
			}
			updates <- r
		}
	}()
	w.t.Cleanup(leave)
	return updates, leave
}

// until waits for the pushed room to look right.
func until(t *testing.T, updates chan seenRoom, what string, ok func(seenRoom) bool) seenRoom {
	t.Helper()
	for late := time.After(5 * time.Second); ; {
		select {
		case r := <-updates:
			if ok(r) {
				return r
			}
		case <-late:
			t.Fatal("never: ", what)
		}
	}
}

func TestRooms(t *testing.T) {
	w := newWorld(t)
	var made struct{ Room, Host string }
	w.json("member", "/api/room/new", object{"server": "J", "id": "e1", "poster": "e1", "title": "Show"}, &made)
	host, _ := w.join(made.Room, "h", "Jake", made.Host)
	ann, annLeaves := w.join(made.Room, "a", " Ann ", "guess")
	act := func(status int, id, do string, more object) seenRoom {
		t.Helper()
		call := object{"room": made.Room, "member": id, "do": do}
		maps.Copy(call, more)
		var r seenRoom
		raw := w.call("newcomer", status, "/api/room/act", call)
		json.Unmarshal(raw, &r)
		return r
	}

	// The lobby
	r := until(t, host, "both here", func(r seenRoom) bool { return len(r.People) == 2 })
	if r.Started || !r.Host || !r.People[0].Host || r.People[1].Name != "Ann" || r.People[1].Host {
		t.Errorf("%+v", r)
	}
	act(200, "a", "ready", object{"on": true})
	until(t, host, "Ann ready", func(r seenRoom) bool { return r.People[1].Ready })
	act(400, "a", "start", nil)
	act(400, "a", "everyone", object{"on": false})
	act(400, "x", "play", nil) // not in the room
	w.call("newcomer", 400, "/api/room/act", object{"room": made.Room, "member": "a", "do": "seek", "pos": -1})
	if string(w.call("newcomer", 200, "/api/room/"+made.Room+"/picture?size=wide", nil)) != "wide" {
		t.Error("members must see what they are about to watch")
	}

	// The link alone opens nothing: a room needs an account.
	for _, p := range []string{"events", "act", "play"} {
		w.call("", 401, "/api/room/"+p, object{"room": made.Room, "member": "z"})
	}
	w.call("", 401, "/api/room/"+made.Room+"/picture", nil)

	// Nobody starts until everyone has the video
	act(200, "h", "start", nil)
	r = until(t, ann, "started", func(r seenRoom) bool { return r.Started })
	if !r.Waiting || r.Playing || len(r.Missing) != 2 || r.Take != 1 {
		t.Errorf("%+v", r)
	}
	act(200, "h", "ready", object{"step": r.Step})
	if r = act(200, "a", "ready", object{"step": r.Step - 1}); r.Playing {
		t.Error("ready for an older moment must not count")
	}
	if r = act(200, "a", "ready", object{"step": r.Step}); !r.Playing || r.Waiting || r.At <= r.Now || r.At > r.Now+1000 {
		t.Errorf("must start together, a moment from now: %+v", r)
	}

	// Skipping waits again and keeps playing after; pausing meanwhile is respected
	r = act(200, "a", "seek", object{"pos": 40})
	if !r.Waiting || r.Pos != 40 {
		t.Errorf("%+v", r)
	}
	act(200, "h", "pause", nil)
	act(200, "h", "ready", object{"step": r.Step})
	if r = act(200, "a", "ready", object{"step": r.Step}); r.Playing || r.Waiting || r.Pos != 40 {
		t.Errorf("%+v", r)
	}
	if r = act(200, "a", "play", nil); !r.Playing || r.Pos != 40 {
		t.Errorf("%+v", r)
	}

	// Someone's video runs dry: hold once, not over and over
	r = act(200, "a", "stall", object{"step": r.Step})
	if !r.Waiting {
		t.Error("must wait for whoever is buffering")
	}
	act(200, "h", "ready", object{"step": r.Step})
	r = act(200, "a", "ready", object{"step": r.Step})
	if r = act(200, "a", "stall", object{"step": r.Step}); r.Waiting {
		t.Error("one slow connection must not hold everyone up again")
	}

	// Only the host has the remote
	act(200, "h", "everyone", object{"on": false})
	act(400, "a", "pause", nil)
	if r = act(200, "h", "pause", nil); r.Playing {
		t.Error("the host can always pause")
	}

	// The next title comes after a countdown, unless the host stays
	pick := object{"room": made.Room, "host": made.Host, "server": "P", "id": "7", "title": "Film", "delay": 1}
	w.call("member", 400, "/api/room/pick", object{"room": made.Room, "host": "guess", "server": "P", "id": "7"})
	w.call("", 401, "/api/room/pick", pick)
	w.call("member", 200, "/api/room/pick", pick)
	until(t, ann, "countdown", func(r seenRoom) bool { return r.Next != nil && r.Next.Title == "Film" })
	act(200, "h", "stay", nil)
	w.call("member", 200, "/api/room/pick", pick)
	r = until(t, ann, "next title", func(r seenRoom) bool { return r.Take == 2 })
	if r.Title != "Film" || !r.Waiting || r.Pos != 0 {
		t.Errorf("%+v", r)
	}
	var p started
	w.json("newcomer", "/api/room/play", object{"room": made.Room, "server": "J", "id": "e1"}, &p)
	if !strings.Contains(p.URL, "/library/parts/5/") {
		t.Error("a guest must only get the room's own title: ", p.URL)
	}

	// Nobody waits for someone who left
	act(200, "h", "ready", object{"step": r.Step})
	annLeaves()
	until(t, host, "goes on without Ann", func(r seenRoom) bool { return r.Take == 2 && r.Playing })
	w.join(made.Room, "a2", "Ann", "")
	if r = act(200, "h", "", nil); len(r.People) != 2 {
		t.Errorf("someone who comes back must not be there twice: %+v", r.People)
	}
	if r = act(200, "h", "lobby", nil); r.Started {
		t.Error("back to the lobby")
	}

	w.call("newcomer", 404, "/api/room/play", object{"room": "guess"})
	w.call("newcomer", 404, "/api/room/act", object{"room": "guess", "member": "a"})
	w.call("newcomer", 404, "/api/room/events", object{"room": "guess", "member": "a"})
	w.call("newcomer", 404, "/api/room/guess/picture", nil)
	w.call("newcomer", 400, "/api/room/act", object{"room": made.Room, "member": "h"}, "Content-Type", "text/plain")
}

func TestAddingServers(t *testing.T) {
	w := newWorld(t)
	var tries []string
	fake := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		tries = append(tries, r.URL.Path)
		switch r.URL.Path {
		case "/media/System/Info/Public":
			io.WriteString(rw, `{"ServerName":"Den","Version":"10.11"}`)
		case "/media/Users/AuthenticateByName":
			var d struct{ Username, Pw string }
			json.NewDecoder(r.Body).Decode(&d)
			if d.Username != "ann" || d.Pw != "right" {
				rw.WriteHeader(401)
				return
			}
			io.WriteString(rw, `{"AccessToken":"`+token+`","User":{"Id":"u9","Name":"Ann"}}`)
		default:
			rw.WriteHeader(404)
		}
	}))
	defer fake.Close()
	typed := strings.TrimPrefix(fake.URL, "http://") + "/media/web/index.html"
	add := func(password string) object {
		return object{"type": "jellyfin", "address": typed, "username": "ann", "password": password}
	}
	w.call("owner", 400, "/api/connect", add("wrong"))
	w.call("owner", 200, "/api/connect", add("right"))
	if len(w.saved) != 1 || w.saved[0].URL != fake.URL+"/media" || w.saved[0].Name != "Den" || w.saved[0].UserID != "u9" || w.saved[0].Token != token {
		t.Errorf("%+v", w.saved)
	}
	tries = nil
	if got := string(w.call("newcomer", 400, "/api/connect", add("right"))); !strings.Contains(got, "private network") || len(tries) > 0 {
		t.Errorf("an invited person reached into the home network: %s %v", got, tries)
	}
	for _, bad := range []string{"", "ftp://a", "http://u:p@a", "file:///etc/passwd"} {
		w.call("owner", 400, "/api/connect", object{"type": "emby", "address": bad})
	}
	w.call("owner", 400, "/api/connect", object{"type": "kodi"})
}

func TestPublicAddress(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "2606:4700::1": true, "127.0.0.1": false, "10.1.1.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.100.1.1": false, "::1": false, "fd00::1": false, "fe80::1": false, "0.0.0.0": false} {
		if publicAddress(netip.MustParseAddr(ip)) != want {
			t.Error(ip)
		}
	}
}

func TestPlexSignIn(t *testing.T) {
	w := newWorld(t)
	approved := false
	server := func(id string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Plex-Token") != "" {
				t.Error("a token went to a server before it proved who it is")
			}
			io.WriteString(rw, `{"MediaContainer":{"machineIdentifier":"`+id+`"}}`)
		}))
	}
	relay, direct, imposter := server("m1"), server("m1"), server("other")
	plex := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/pins":
			io.WriteString(rw, `{"id":5,"code":"abc"}`)
		case r.URL.Path == "/api/v2/pins/5" && !approved:
			io.WriteString(rw, `{"authToken":null}`)
		case r.URL.Path == "/api/v2/pins/5":
			io.WriteString(rw, `{"authToken":"account-token"}`)
		case r.Header.Get("X-Plex-Token") == "account-token":
			fmt.Fprintf(rw, `[{"name":"Phone","provides":"client","clientIdentifier":"p","accessToken":"x"},{"name":"Den","provides":"server","owned":true,"clientIdentifier":"m1","accessToken":%q,
"connections":[{"uri":%q,"local":true},{"uri":"http://127.0.0.1:9","local":true},{"uri":%q,"relay":true},{"uri":%q}]}]`, token, imposter.URL, relay.URL, direct.URL)
		default:
			rw.WriteHeader(401)
		}
	}))
	old1, old2 := plexTV, plexClients
	plexTV, plexClients = plex.URL, plex.URL
	t.Cleanup(func() {
		plexTV, plexClients = old1, old2
		for _, s := range []*httptest.Server{relay, direct, imposter, plex} {
			s.Close()
		}
	})
	var pin struct{ Key, Code string }
	w.json("owner", "/api/connect/plex", object{}, &pin)
	var state struct {
		Approved bool
		Servers  []struct{ ID, Name string }
	}
	w.json("owner", "/api/connect/plex/"+pin.Key, nil, &state)
	if state.Approved || pin.Code != "abc" {
		t.Error("approved too early")
	}
	approved = true
	w.call("member", 404, "/api/connect/plex/"+pin.Key, nil) // someone else's approval
	w.json("owner", "/api/connect/plex/"+pin.Key, nil, &state)
	if !state.Approved || len(state.Servers) != 1 || state.Servers[0].Name != "Den" {
		t.Errorf("%+v", state)
	}
	w.call("owner", 400, "/api/connect", object{"type": "plex", "key": pin.Key, "servers": []string{}})
	var answer struct{ Failed map[string]string }
	w.json("owner", "/api/connect", object{"type": "plex", "key": pin.Key, "servers": []string{"p", "m1"}}, &answer)
	if len(answer.Failed) != 1 || answer.Failed["p"] == "" {
		t.Errorf("one server failing must not stop the others: %+v", answer)
	}
	if len(w.saved) != 1 || w.saved[0].URL != direct.URL || w.saved[0].Token != token {
		t.Errorf("must pick the direct address that proved itself: %+v", w.saved)
	}
	w.call("owner", 200, "/api/connect", object{"type": "plex", "key": pin.Key, "servers": []string{"m1"}})
	w.call("owner", 404, "/api/connect/plex/"+pin.Key, nil) // used up once everything worked
}

// A slow relay still counts, and a server that can't be reached says why.
func TestPlexReach(t *testing.T) {
	old := answerTime
	answerTime = 900 * time.Millisecond
	t.Cleanup(func() { answerTime = old })
	auth := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { io.WriteString(rw, `{"data":{}}`) }))
	t.Cleanup(auth.Close)
	auther, _ := url.Parse(auth.URL)
	app := &App{auth: auther}
	server := func(id string, wait time.Duration, status int) string {
		s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			time.Sleep(wait)
			rw.WriteHeader(status)
			io.WriteString(rw, `{"MediaContainer":{"machineIdentifier":"`+id+`"}}`)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	const closed = "http://127.0.0.1:9"
	at := func(uri, kind string) string {
		return fmt.Sprintf(`{"uri":%q,"local":%t,"relay":%t}`, uri, kind == "local", kind == "relay")
	}
	for _, c := range []struct {
		connections, presence, want string
	}{
		{at(closed, "") + "," + at(server("m1", 500*time.Millisecond, 200), "relay"), "true", ""},
		{at(server("m1", 5*time.Second, 200), "") + "," + at(server("m1", 0, 200), ""), "true", ""}, // doesn't wait for the silent one
		{at(closed, ""), "false", "offline"},
		{at(closed, "local"), "true", "own home network"},
		{at(closed, ""), "true", "refused"},
		{at(server("m1", 0, 403), ""), "true", "HTTP 403"},
		{at(server("other", 0, 200), ""), "true", "something else"},
		{at(server("m1", 1200*time.Millisecond, 200), ""), "true", "in time"},
	} {
		var servers []plexServer
		began := time.Now()
		if err := json.Unmarshal([]byte(`[{"name":"Den","owned":true,"clientIdentifier":"m1","accessToken":"x","presence":`+c.presence+`,"connections":[`+c.connections+`]}]`), &servers); err != nil {
			t.Fatal(err)
		}
		err := app.addPlexServer(t.Context(), &User{ID: "u", Role: "owner"}, &plexPin{client: "c"}, servers, "m1")
		if got := fmt.Sprint(err); (c.want == "") != (err == nil) || !strings.Contains(got, c.want) && err != nil || strings.Contains(got, "127.0.0.1") {
			t.Errorf("wanted %q, got %v", c.want, err)
		}
		if took := time.Since(began); err == nil && took > 850*time.Millisecond {
			t.Errorf("took %v for %s", took, c.connections)
		}
	}
}

func TestOwnDomains(t *testing.T) {
	got := ownDomains([]plexAddress{
		{URI: "https://plex.example.com:32400"}, {URI: "http://plex.example.com:80"}, {URI: "https://media.example.com:8443/plex/"}, {URI: "https://done.example.com"},
		{URI: "https://203-0-113-5.abc.plex.direct:32400"}, {URI: "http://203.0.113.5:32400"}, {URI: "http://[2001:db8::1]:32400"}, {URI: "http://tower:32400", Local: true}, {URI: "https://relay.example.com:8443", Relay: true}})
	want := []plexAddress{{URI: "https://plex.example.com"}, {URI: "https://media.example.com/plex"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

// An app learns how to get a play inside the home, but only for the person's own sign-in.
func TestHome(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, `{"Id":"e1-server","LocalAddresses":["http://192.168.4.20:8096"],"LocalAddress":"http://10.0.0.5:8096"}`)
	}))
	defer s.Close()
	at := s.URL
	c := Connection{Type: "emby", URL: at, Token: token, Trusted: true, Own: true}
	play := &Play{on: adapterFor(c), Entry: "/Videos/7/stream?static=true", Device: "mizly-1~2"}
	got := play.near(t.Context())
	if fmt.Sprint(got["type"], got["id"], got["tried"]) != fmt.Sprint("emby", "e1-server", []string{"http://192.168.4.20:8096", "http://10.0.0.5:8096", at}) {
		t.Error("wrong server: ", got)
	}
	if u, err := url.Parse(fmt.Sprint(got["at"])); err != nil || u.Path != "/Videos/7/stream" || u.Query().Get("static") != "true" || u.Query().Get("api_key") != token {
		t.Error("not a complete path: ", got["at"])
	}
	c.Own = false
	play.on = adapterFor(c)
	if play.near(t.Context()) != nil {
		t.Error("a shared server's sign-in must stay here")
	}
}

// Video goes straight from the media server only to the person whose sign-in it is.
func TestDirect(t *testing.T) {
	w := newWorld(t)
	at := w.fake(plexRoutes(), "X-Plex-Token")
	c := Connection{Type: "plex", URL: at, Token: token, Trusted: true, Own: true}
	h := newHub()
	link := func(c Connection, kbps int) string {
		_, play, err := h.StartPlay(t.Context(), adapterFor(c), Want{ID: "7", Kbps: kbps})
		if err != nil {
			t.Fatal(err)
		}
		return play.direct(t.Context())
	}
	if got := link(c, 0); got != "" {
		t.Error("a server on a private network must go through Mizly: ", got)
	}
	alsoPublic = strings.TrimPrefix(at, "http://")
	defer func() { alsoPublic = "" }()
	for _, kbps := range []int{0, 4000} { // the file itself, and a converted one
		got := link(c, kbps)
		res, err := http.Get(strings.Replace(got, "X-Plex-Token=", "ignored=", 1))
		if err != nil || res.StatusCode != 401 {
			t.Error("the fake server must want its header: ", got)
		}
		u, _ := url.Parse(got)
		if !strings.HasPrefix(got, at+"/") || u.Query().Get("X-Plex-Token") != token || u.Query().Get("X-Plex-Client-Identifier") == "" || kbps > 0 && u.Query().Get("path") != "/library/metadata/7" {
			t.Error("not a complete address: ", got)
		}
	}
	shared := c
	shared.Own = false
	if got := link(shared, 0); got != "" {
		t.Error("a shared server's sign-in must stay here: ", got)
	}

	made := h.NewRoom(roomTitle{on: adapterFor(c), id: "7"}, "").(object)
	friend := c
	friend.Token = "friend-" + token
	answer, err := h.JoinPlay(t.Context(), made["room"].(string), Want{}, sources{adapterFor(friend)})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := url.Parse(fmt.Sprint(answer.(object)["direct"])); u.Query().Get("X-Plex-Token") != friend.Token {
		t.Error("a friend with their own sign-in goes straight to the server, with that sign-in: ", u)
	}
	answer, err = h.JoinPlay(t.Context(), made["room"].(string), Want{}, sources{adapterFor(shared)})
	if raw, _ := json.Marshal(answer); err != nil || strings.Contains(string(raw), token) || strings.Contains(string(raw), "direct") {
		t.Errorf("a room guest got the host's sign-in: %s %v", raw, err)
	}

	named := func(kind, body string) Adapter {
		s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { io.WriteString(rw, body) }))
		t.Cleanup(s.Close)
		return adapterFor(Connection{Type: kind, URL: s.URL, Trusted: true, Own: true})
	}
	plex, jelly := `{"MediaContainer":{"machineIdentifier":"one"}}`, `{"Id":"one"}`
	other, here, box := named("plex", `{"MediaContainer":{"machineIdentifier":"two"}}`), named("plex", plex), named("jellyfin", jelly)
	all := sources{other, box, here}
	if all.same(t.Context(), named("plex", plex).Conn()) != here || all.same(t.Context(), named("jellyfin", jelly).Conn()) != box {
		t.Error("the same server at another address")
	}
	if all.same(t.Context(), named("plex", "{}").Conn()) != nil || all.same(t.Context(), named("emby", jelly).Conn()) != nil {
		t.Error("not the same server")
	}
	for _, kind := range []string{"jellyfin", "silo", "emby"} {
		if q := adapterFor(Connection{Type: kind, Token: token}).Pass("d"); q.Get("api_key") != token || (q.Get("ApiKey") == token) == (kind == "emby") {
			t.Error(kind, q)
		}
	}
}

func TestRemember(t *testing.T) {
	var said []string
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		q := r.URL.Query()
		said = append(said, r.URL.Path+" "+q.Get("ratingKey")+q.Get("state")+q.Get("time")+"/"+q.Get("duration")+string(body))
	}))
	defer s.Close()
	for kind, want := range map[string][]string{
		"plex": {"/:/timeline 7playing1500/60000", "/:/timeline 7paused2000/60000", "/:/timeline 7stopped3000/60000"},
		"jellyfin": {`/Sessions/Playing /{"CanSeek":true,"IsPaused":false,"ItemId":"7","PlaySessionId":"","PositionTicks":15000000}`,
			`/Sessions/Playing/Progress /{"CanSeek":true,"IsPaused":true,"ItemId":"7","PlaySessionId":"","PositionTicks":20000000}`,
			`/Sessions/Playing/Stopped /{"CanSeek":true,"IsPaused":false,"ItemId":"7","PlaySessionId":"","PositionTicks":30000000}`}} {
		on := adapterFor(Connection{Type: kind, URL: s.URL, Token: token, Trusted: true})
		watch := func(p *Play) []string {
			said = nil
			p.remember(t.Context(), Place{1.5, 60, false, false}, false)
			p.remember(t.Context(), Place{2, 60, true, false}, false)
			p.remember(t.Context(), Place{3, 60, false, false}, true)
			p.remember(t.Context(), Place{4, 60, false, false}, false) // late
			return said
		}
		if got := watch(&Play{on: on, item: "7", mine: true}); !slices.Equal(got, want) {
			t.Errorf("%s: %q", kind, got)
		}
		if got := watch(&Play{on: on, item: "7"}); len(got) > 0 {
			t.Error("someone else's sign-in must not remember what a guest watched: ", got)
		}
		said = nil
		(&Play{on: on, item: "7", mine: true}).remember(t.Context(), Place{0, 60, false, false}, true)
		if len(said) > 0 {
			t.Error("a title nobody started must not lose its place: ", said)
		}
	}
}

func TestMark(t *testing.T) {
	var said string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		said = r.Method + " " + r.URL.String() + " " + string(body)
		if strings.Contains(r.URL.String(), "broken") {
			w.WriteHeader(500)
		}
	}))
	defer s.Close()
	const lib = "identifier=com.plexapp.plugins.library&key=7"
	all := sources{}
	for _, kind := range []string{"plex", "jellyfin", "emby", "theirs"} {
		c := Connection{ID: kind, Type: kind, URL: s.URL, Token: token, UserID: "u1", Trusted: true, Own: true}
		if kind == "theirs" {
			c.Type, c.Own = "plex", false
		}
		all = append(all, adapterFor(c))
	}
	ask := func(body string) error {
		said = ""
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		_, err := (&App{}).mark(httptest.NewRecorder(), r, &User{all: all})
		return err
	}
	for _, c := range [][3]string{
		{"plex", "watched", "GET /:/scrobble?" + lib + " "}, {"plex", "unwatched", "GET /:/unscrobble?" + lib + " "},
		{"plex", "forget", "PUT /actions/removeFromContinueWatching?ratingKey=7 "}, {"plex", "rate", "PUT /:/rate?" + lib + "&rating=9 "},
		{"jellyfin", "watched", "POST /UserPlayedItems/7?userId=u1 "}, {"jellyfin", "unwatched", "DELETE /UserPlayedItems/7?userId=u1 "},
		{"jellyfin", "forget", `POST /UserItems/7/UserData?userId=u1 {"PlaybackPositionTicks":0}`},
		{"emby", "watched", "POST /Users/u1/PlayedItems/7?userId=u1 "}, {"emby", "forget", "POST /Users/u1/Items/7/HideFromResume?Hide=true&userId=u1 "}} {
		if err := ask(`{"what":"` + c[1] + `","stars":4.5,"items":[{"server":"` + c[0] + `","id":"7"}]}`); err != nil || said != c[2] {
			t.Errorf("%s %s: %q %v", c[0], c[1], said, err)
		}
	}
	for _, bad := range []string{`{"what":"watched","items":[{"server":"theirs","id":"7"}]}`, `{"what":"delete","items":[{"server":"plex","id":"7"}]}`, `{"what":"watched","items":[]}`,
		`{"what":"watched","items":[{"server":"plex","id":"../7"}]}`, `{"what":"rate","stars":6,"items":[{"server":"plex","id":"7"}]}`} {
		if ask(bad) == nil || said != "" {
			t.Errorf("taken: %s, asked %q", bad, said)
		}
	}
	if ask(`{"what":"watched","items":[{"server":"plex","id":"broken"}]}`) == nil {
		t.Error("a refusal must be said")
	}
}

// What a title's own page shows, from both kinds of servers. A file's place on the disk must never be in it.
func TestAbout(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/library") {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"type":"movie","ratingKey":"7","title":"Film","year":2009,"viewCount":2,"userRating":9,"duration":600000,"Genre":[{"tag":"Drama"}],"Director":[{"tag":"Cy"}],"Writer":[{"tag":"Di","thumb":"https://pictures/di.jpg"}],"tagline":"Short","Role":[{"tag":"Ann","role":"Mia","thumb":"https://pictures/ann.jpg"},{"tag":"Bo","thumb":"/local"}],
"Media":[{"container":"mkv","videoCodec":"hevc","width":3840,"height":2160,"bitrate":60000,"Part":[{"id":1,"key":"/k","file":"/secret/film.mkv","size":5000,"Stream":[{"streamType":1,"codec":"hevc","colorTrc":"smpte2084","DOVIProfile":8}]}]}]}]}}`)
			return
		}
		io.WriteString(w, `{"Items":[{"Id":"7","Type":"Movie","Name":"Film","Genres":["Drama"],"UserData":{"Played":true},"People":[{"Id":"p1","Name":"Ann","Role":"Mia","Type":"Actor","PrimaryImageTag":"x"},{"Id":"p2","Name":"Bo","Type":"Director"}],
"MediaSources":[{"Id":"7","Path":"/secret/film.mkv","Container":"mkv","Size":5000,"Bitrate":60000000,"MediaStreams":[{"Type":"Video","Codec":"hevc","Width":3840,"Height":2160,"VideoRangeType":"DOVIWithHDR10"}]}]}]}`)
	}))
	defer s.Close()
	for kind, want := range map[string][]string{
		"plex": {`"seen":true`, `"container":"mkv","video":"hevc","range":"Dolby Vision 8","width":3840,"height":2160,"kbps":60000,"size":5000}`, `"rating":4.5`, `"genres":["Drama"],"by":["Cy"],"wrote":["Di"],"tagline":"Short"`, `{"name":"Cy","role":"Director"},{"name":"Di","role":"Writer","picture":"https://pictures/di.jpg"},{"name":"Ann"`,
			`{"name":"Ann","role":"Mia","picture":"https://pictures/ann.jpg"},{"name":"Bo","role":""}`},
		"jellyfin": {`"seen":true`, `"container":"mkv","video":"hevc","range":"Dolby Vision","width":3840,"height":2160,"kbps":60000,"size":5000}`, `"genres":["Drama"],"by":["Bo"]`,
			`{"name":"Ann","role":"Mia","id":"p1"},{"name":"Bo","role":"Director"}`}} {
		i, err := adapterFor(Connection{Type: kind, URL: s.URL, Token: token, Trusted: true}).Item(t.Context(), "7")
		got, _ := json.Marshal(i)
		for _, part := range want {
			if err != nil || !strings.Contains(string(got), part) {
				t.Errorf("%s has no %s: %s %v", kind, part, got, err)
			}
		}
		if strings.Contains(string(got), "secret") || kind != "plex" && strings.Contains(string(got), "rating\"") {
			t.Errorf("%s says too much: %s", kind, got)
		}
	}
}

// The week for the admin page: a play counts once somebody really watches it, and a restart keeps what was there.
func TestWeek(t *testing.T) {
	h, file := newHub(), filepath.Join(t.TempDir(), "busy.json")
	now := time.Now().Unix() / 3600
	os.WriteFile(file, fmt.Appendf(nil, `[{"at":%d,"peak":9},{"at":%d,"peak":4,"carried":5,"plays":{"on tv":1}},null]`, now-history, now-2), 0o600)
	p := &Play{How: "convert", screen: "tv", used: time.Now(), on: adapterFor(Connection{Type: "silo"}), kbps: 8000}
	h.plays["a"], h.plays["asked only"] = p, &Play{used: time.Now()}
	run := func(h *Hub, meanwhile func()) {
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { h.remember(ctx, file); close(done) }()
		for ready := false; !ready; time.Sleep(time.Millisecond) {
			h.mu.Lock()
			ready = len(h.hours) > 0
			h.mu.Unlock()
		}
		meanwhile()
		stop()
		<-done
	}
	run(h, func() {
		h.carried.Add(100)
		h.report(p, Place{At: 100}, "direct", false)
		later := func(at, seconds float64, over bool) {
			p.heard = time.Now().Add(-time.Duration(seconds * float64(time.Second)))
			h.report(p, Place{At: at, Paused: at == 5}, "direct", over)
		}
		later(110, 10, false) // ten seconds of 8 Mbps
		later(5, 0, false)    // skipped back, paused
		later(900, 10, false) // paused, then skipped
		later(903, 3, true)
		h.carried.Add(10)
	})
	again := newHub()
	run(again, func() {})
	got, _ := json.Marshal(again.hours)
	if want := fmt.Sprintf(`[{"at":%d,"peak":4,"carried":5,"straight":{},"plays":{"on tv":1}},{"at":%d,"peak":1,"carried":110,"straight":{"direct silo":13000000},"plays":{"from silo":1,"how convert":1,"on tv":1}}]`, now-2, now); string(got) != want {
		t.Errorf("%s\nexpected %s", got, want)
	}
	t.Setenv("DATA_DIR", ".")
	if o := h.overview().(object); o["watching"] != 1 || o["machine"].(object)["left"] == nil {
		t.Error(o)
	}
}

// Inside an app there are no accounts: whoever has the app's key is in, and nobody else.
func TestLocal(t *testing.T) {
	folder := t.TempDir()
	answers := ""
	at := func(name string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(answers, name) {
				w.WriteHeader(502)
				return
			}
			if r.URL.Path != "/identity" || r.Header.Get("X-Plex-Token") != "" {
				t.Error("asked before knowing who it is:", r.URL)
			}
			io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"`+map[bool]string{true: "someone-else", false: "m1"}[strings.Contains(answers, "hotel")]+`"}}`)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	home, away := at("home"), at("away")
	open := func(key string) (*local, func(who string, status int, path string, body any) string) {
		l, err := openLocal(folder, key)
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewServer((&App{hub: newHub(), pins: map[string]*plexPin{}, local: l}).routes())
		t.Cleanup(s.Close)
		w := &world{t: t, base: s.URL}
		return l, func(who string, status int, path string, body any) string {
			return string(w.call("", status, path, body, "Cookie", "a=b; mizly="+who))
		}
	}
	l, call := open("")
	for _, path := range []string{"/api/home", "/api/connections", "/api/auth/get-session"} {
		call("guess", 401, path, nil)
	}
	call("", 404, "/open/guess", nil)
	call("", 200, "/open/"+l.key, nil)
	if got := call(l.key, 200, "/api/auth/get-session", nil); !strings.Contains(got, `"local":true`) {
		t.Error(got)
	}
	call(l.key, 200, "/api/prefs", object{"order": slices.Repeat([]string{"a library"}, 5000)}) // more than any other question may hold
	call(l.key, 200, "/api/prefs", object{"theme": "black"})
	call(l.key, 400, "/api/people", nil)
	if err := l.ask("POST", "connections?user=x", "", object{"add": object{"type": "plex", "name": "Den", "url": away, "token": token, "machine": "m1", "ways": []string{home, away}}}, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(l.file)
	if bytes.Contains(raw, []byte(token)) || bytes.Contains(raw, []byte("Den")) {
		t.Error("what the device keeps must be locked")
	}

	l, call = open("") // the next start
	if got := call(l.key, 200, "/api/prefs", nil); got != `{"theme":"black"}`+"\n" {
		t.Error(got)
	}
	url := func() string {
		var u User
		l.has.Connections[0].checked = time.Time{}
		if err := l.ask("GET", "session", "mizly="+l.key, nil, &u); err != nil || len(u.Connections) != 1 || !u.Connections[0].Trusted || u.Connections[0].Token != token {
			t.Error(u, err)
		}
		return u.Connections[0].URL
	}
	for _, x := range []struct{ up, want string }{{"home away", home}, {"away", away}, {"", away}, {"home", home}} {
		if answers = x.up; url() != x.want {
			t.Errorf("with %q up: %s", x.up, url())
		}
	}
	// Elsewhere another server answers at the address from home: it isn't used, and what's kept stays.
	if answers = "home hotel"; url() != "" || l.has.Connections[0].URL != home {
		t.Error("used somebody else's server")
	}
	// One from an older version learns who it is where it was last, and believes nobody else.
	l.has.Connections[0].Machine = ""
	if answers = "home"; url() != home || l.has.Connections[0].Machine != "m1" {
		t.Error("didn't learn its name", l.has.Connections[0])
	}
	id := l.has.Connections[0].ID
	if got := call(l.key, 200, "/api/connections", object{"remove": id}); strings.Contains(got, "Den") {
		t.Error(got)
	}
	if l, _ = open(base64.StdEncoding.EncodeToString(make([]byte, 32))); len(l.has.Connections) != 0 { // another key: starts over instead of failing
		t.Error("opened with the wrong key")
	}
}

// Newer pages come from the first place that has them, only when they are signed, and go away again if they don't open.
func TestPages(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	pages := func(at int64, needs int) []byte {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		for name, text := range map[string]string{"index.html": fmt.Sprint("page ", at), "made.json": fmt.Sprintf(`{"at":%d,"needs":%d}`, at, needs)} {
			f, _ := z.Create(name)
			io.WriteString(f, text)
		}
		z.Close()
		return append(ed25519.Sign(private, out.Bytes()), out.Bytes()...)
	}
	type place struct {
		*httptest.Server
		has   []byte
		times int
	}
	open := func() *place {
		p := &place{}
		p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tag := fmt.Sprintf(`"%x"`, sha256.Sum256(p.has))
			if w.Header().Set("ETag", tag); p.has == nil {
				w.WriteHeader(502)
			} else if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(304)
			} else {
				p.times++
				w.Write(p.has)
			}
		}))
		t.Cleanup(p.Close)
		return p
	}
	cloud, github := open(), open()
	inside := fstest.MapFS{"index.html": {Data: []byte("page 10")}, "made.json": {Data: []byte(`{"at":10,"needs":1}`)}}
	folder := t.TempDir()
	start := func(want string) *newPages {
		t.Helper()
		one := newPagesIn(folder, cloud.URL, github.URL)
		one.signer = public
		if got, _ := fs.ReadFile(one.pick(inside), "index.html"); string(got) != want {
			t.Errorf("%s, expected %s", got, want)
		}
		return one
	}
	look := func(p *newPages, works bool) {
		t.Helper()
		if err := p.look(t.Context()); (err == nil) != works {
			t.Error(err)
		}
	}
	look(start("page 10"), false) // both are down

	cloud.has, github.has = pages(20, level), pages(20, level)
	a := start("page 10")
	look(a, true)
	if !a.opened() || github.times != 0 {
		t.Error("the cloud comes first", github.times)
	}
	look(a, true)
	if cloud.times != 1 {
		t.Error("fetched again what it has", cloud.times)
	}
	if start("page 20").opened() {
		t.Error("there is nothing newer")
	}

	cloud.has, github.has = nil, pages(30, level) // the cloud is down
	look(start("page 20"), true)
	start("page 30").opened()
	cloud.has, github.has = pages(20, level), pages(40, level) // the cloud is behind, or sends an old one again on purpose
	look(start("page 30"), true)
	start("page 40").opened()

	forged := pages(90, level)
	forged[len(forged)-1] ^= 1
	_, other, _ := ed25519.GenerateKey(nil)
	foreign := append(ed25519.Sign(other, pages(91, level)[64:]), pages(91, level)[64:]...)
	for _, bad := range [][]byte{forged, foreign, pages(92, level)[64:], []byte("no"), {}, pages(93, level+1), pages(5, level)} {
		cloud.has, github.has = bad, nil
		start("page 40").look(t.Context())
		start("page 40")
	}
	cloud.has, github.has = forged, pages(50, level) // broken into, but GitHub still works
	look(start("page 40"), true)
	start("page 50").opened()

	cloud.has, github.has = pages(60, level), nil // these never open
	look(start("page 50"), true)
	start("page 60")
	start("page 60")
	start("page 10")
	look(start("page 10"), true)
	if start("page 10").opened() {
		t.Error("offers what doesn't work")
	}
	cloud.has = pages(70, level)
	look(start("page 10"), true)
	start("page 70").opened()

	before := start("page 70") // the program before this one left some pages alone, because it was too old for them
	before.kept.Tags[cloud.URL], before.kept.Level = "seen", level-1
	before.save()
	if tags := start("page 70").kept.Tags; len(tags) != 0 {
		t.Error("a newer program doesn't look at them again", tags)
	}

	os.WriteFile(filepath.Join(folder, "pages.bin"), []byte("half a fi"), 0o600) // the disk was full
	look(start("page 10"), true)
	start("page 70")

	// The cloud's own copy, also of pages for newer apps, which it keeps when GitHub is down
	github.has = pages(80, level+1)
	mirror := newPagesIn(t.TempDir(), github.URL)
	mirror.signer, mirror.copies = public, true
	h := (&App{hub: newHub(), pins: map[string]*plexPin{}, pages: mirror}).routes()
	get := func(tag string) *httptest.ResponseRecorder {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/apps/pages-2.bin", nil)
		r.Header.Set("If-None-Match", tag)
		h.ServeHTTP(w, r)
		return w
	}
	if get("").Code != 404 {
		t.Error("it has none yet")
	}
	look(mirror, true)
	want := github.has
	github.has = nil
	look(mirror, false)
	if got := get(""); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), want) || get(got.Header().Get("ETag")).Code != 304 {
		t.Error(got.Code, got.Header())
	}
}

func TestSlow(t *testing.T) {
	if got := explain(fmt.Errorf("get: %w", context.DeadlineExceeded)); !strings.Contains(got, "too long") {
		t.Error(got)
	}
}

// The same title on two servers is known by its public ids, however each server writes them.
func TestPublicIDs(t *testing.T) {
	var m plexItem
	err := json.Unmarshal([]byte(`{"type":"movie","ratingKey":"1","title":"Film","guid":"plex://movie/5d","Guid":[{"id":"imdb://tt1"},{"id":"tmdb://603"}]}`), &m)
	if got := plexCard(m).IDs; err != nil || !slices.Equal(got, []string{"imdb:tt1", "tmdb:603", "plex:movie/5d"}) {
		t.Error(got, err)
	}
	for guid, want := range map[string]string{"com.plexapp.agents.themoviedb://603?lang=en": "tmdb:603", "com.plexapp.agents.imdb://tt1?lang=en": "imdb:tt1",
		"com.plexapp.agents.thetvdb://9/1/2?lang=en": "", "local://77": "", "": "", "tmdb://": ""} {
		if got := publicID(guid); got != want {
			t.Errorf("%s: %q", guid, got)
		}
	}
	var i embyItem
	err = json.Unmarshal([]byte(`{"Id":"a","Type":"Movie","Name":"Film","ProviderIds":{"Tmdb":"603","Imdb":"tt1","TmdbCollection":"5","Tvdb":null}}`), &i)
	if got := embyCard(i).IDs; err != nil || !slices.Equal(got, []string{"imdb:tt1", "tmdb:603"}) {
		t.Error(got, err)
	}
}

func TestWatched(t *testing.T) {
	var mu sync.Mutex
	said := []string{}
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		said = append(said, r.URL.Path+" "+r.URL.Query().Get("ratingKey")+r.URL.Query().Get("state"))
	}))
	defer s.Close()
	on := func(id, kind string, own bool) Adapter {
		return adapterFor(Connection{ID: id, Type: kind, URL: s.URL, Token: token, Trusted: true, Own: own})
	}
	u := &User{all: sources{on("p", "plex", true), on("j", "jellyfin", true), on("theirs", "plex", false)}}
	ask := func(body string) error {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		_, err := (&App{}).watched(httptest.NewRecorder(), r, u)
		return err
	}
	if err := ask(`{"at":60,"length":600,"also":[{"server":"p","id":"7"},{"server":"j","id":"8"},{"server":"theirs","id":"9"}]}`); err != nil {
		t.Error(err)
	}
	slices.Sort(said)
	if !slices.Equal(said, []string{"/:/timeline 7stopped", "/Sessions/Playing/Stopped "}) {
		t.Errorf("only the person's own servers may hear it: %q", said)
	}
	for _, bad := range []string{`{"at":60,"length":600,"also":[{"server":"p","id":"../7"}]}`, `{"at":60,"length":600,"also":[{"server":"else","id":"7"}]}`, `{"at":60,"length":0}`} {
		if ask(bad) == nil {
			t.Error("taken: ", bad)
		}
	}
}

func TestExpired(t *testing.T) {
	gone := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(401) }))
	defer gone.Close()
	on := func(own bool) Adapter {
		return adapterFor(Connection{ID: "x", Type: "plex", Name: "Den", URL: gone.URL, Token: token, Trusted: true, Own: own})
	}
	for own, want := range map[bool]string{true: "plex", false: ""} { // nobody can renew a sign-in that was shared with them
		if got := (sources{on(own)}).Home(t.Context())["errors"].([]Problem); len(got) != 1 || got[0].Expired != want {
			t.Errorf("own %v: %+v", own, got)
		}
	}
}

// A person's screens see and steer each other, and nobody else's.
func TestDevices(t *testing.T) {
	w := newWorld(t)
	type news struct {
		Devices []struct {
			ID, Name string
			State    *struct{ Title string }
		}
		Orders   []struct{ Do string }
		Replaced bool
	}
	join := func(who, id string) (chan news, func()) {
		ctx, stop := context.WithCancel(t.Context())
		req, _ := http.NewRequestWithContext(ctx, "POST", w.base+"/api/devices/events", strings.NewReader(`{"id":"`+id+`","name":"`+id+`","kind":"tv"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "who", Value: who})
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(err, res)
		}
		got := make(chan news, 50)
		go func() {
			defer close(got)
			defer res.Body.Close()
			for lines := json.NewDecoder(res.Body); ; {
				var n news
				if lines.Decode(&n) != nil {
					return
				}
				got <- n
			}
		}()
		return got, stop
	}
	until := func(what string, from chan news, ok func(news) bool) {
		t.Helper()
		for late := time.After(3 * time.Second); ; {
			select {
			case n, open := <-from:
				if ok(n) {
					return
				}
				if !open {
					t.Fatal("hung up before: ", what)
				}
			case <-late:
				t.Fatal("never came: ", what)
			}
		}
	}
	phone, _ := join("owner", "phone")
	tv, _ := join("owner", "tv")
	stranger, _ := join("member", "stranger")
	until("both screens", phone, func(n news) bool { return len(n.Devices) == 2 })
	w.call("owner", 200, "/api/devices/state", object{"id": "tv", "state": object{"title": "Film"}})
	until("what plays", phone, func(n news) bool {
		return slices.ContainsFunc(n.Devices, func(d struct {
			ID, Name string
			State    *struct{ Title string }
		}) bool {
			return d.State != nil && d.State.Title == "Film"
		})
	})
	w.call("owner", 200, "/api/devices/do", object{"to": []string{"tv"}, "order": object{"do": "pause"}})
	until("the order", tv, func(n news) bool { return len(n.Orders) == 1 && n.Orders[0].Do == "pause" })
	w.call("member", 400, "/api/devices/do", object{"to": []string{"tv", "phone"}, "order": object{"do": "stop"}}) // someone else's
	w.call("member", 404, "/api/devices/state", object{"id": "tv", "state": nil})
	w.call("", 401, "/api/devices/do", object{"to": []string{"tv"}, "order": object{}})
	w.call("member", 200, "/api/devices/state", object{"id": "stranger", "state": nil})
	until("only their own", stranger, func(n news) bool {
		if len(n.Devices) != 1 {
			t.Error("saw someone else's screens: ", n.Devices)
		}
		return true
	})
	again, _ := join("owner", "tv") // a second tab
	until("the first tab to give up", tv, func(n news) bool { return n.Replaced })
	until("two screens still", again, func(n news) bool { return len(n.Devices) == 2 })
}

// An app hears servers on its network. Only those that Mizly can use too are shown, each once, and invited people can't look around in the owner's home.
func TestNear(t *testing.T) {
	w := newWorld(t)
	says := func(what string) string {
		s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { io.WriteString(rw, what) }))
		t.Cleanup(s.Close)
		return s.URL
	}
	emby, other := says(`{"ServerName":"Jay's server","Version":"4.9","Id":"e"}`), says("{}")
	found := object{"found": []object{{"type": "emby", "address": "http://127.0.0.1:1"}, {"type": "emby", "address": emby}, {"type": "emby", "address": emby + "/"}, {"type": "silo", "address": other}, {"type": "kodi", "address": emby}, {"type": "emby", "address": "nonsense"}}}
	var got struct {
		Near []struct{ Type, Address, Name string }
	}
	w.json("owner", "/api/connect/near", found, &got)
	if len(got.Near) != 1 || got.Near[0].Name != "Jay's server" || got.Near[0].Address != emby || got.Near[0].Type != "emby" {
		t.Errorf("the owner sees %+v", got.Near)
	}
	w.json("member", "/api/connect/near", found, &got)
	if len(got.Near) != 0 {
		t.Errorf("an invited person sees %+v", got.Near)
	}
	w.call("", 401, "/api/connect/near", found)
}

// A server whose router gave it another address is found again without starting Mizly anew, and one that doesn't answer keeps the address it had.
func TestMoved(t *testing.T) {
	at, off := "http://192.168.1.20:8096", false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if off {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(object{"Id": "moving", "LocalAddress": at})
	}))
	defer s.Close()
	c, was := &Connection{Type: "jellyfin", URL: s.URL, Own: true, Trusted: true}, aboutLasts
	defer func() { aboutLasts = was }()
	tried := func() []string { return c.near(t.Context())["tried"].([]string) }
	if got := tried(); !slices.Contains(got, at) {
		t.Fatal(got)
	}
	at = "http://192.168.1.99:8096"
	if got := tried(); slices.Contains(got, at) {
		t.Error("it asks every time")
	}
	aboutLasts = 0
	if got := tried(); !slices.Contains(got, at) {
		t.Error("it still looks at the old address: ", got)
	}
	off = true
	if got := tried(); !slices.Contains(got, at) {
		t.Error("it forgot the address: ", got)
	}
}

// The Windows app's own player gets the untouched file, and hears which tracks inside it to take.
func TestEverything(t *testing.T) {
	w := newWorld(t)
	w.plex["/library/metadata/7"] = plexBox("Metadata", plexVideo("7", "avi", "vc1", 10, 90000)) // nothing a browser could play
	p := &Plex{Connection{Type: "plex", URL: w.fake(w.plex, "X-Plex-Token"), Token: token, Trusted: true}}
	for _, c := range []struct {
		audio, sub string
		want       Pick
		file       string
	}{{"", "", Pick{1, 0}, ""}, {"14", "13", Pick{2, 2}, ""}, {"14", "12", Pick{2, 1}, ""}, {"", "15", Pick{1, 0}, "/library/streams/15"}} {
		play, err := p.Play(t.Context(), Want{ID: "7", Audio: c.audio, Sub: c.sub, Can: []string{"everything"}, Draw: true})
		if err != nil || play.How != "original" || play.HLS || play.Pick == nil || *play.Pick != c.want {
			t.Fatalf("%+v: %v, %+v", c, err, play)
		}
		if (play.Subs != nil) != (c.file != "") || c.file != "" && !strings.HasSuffix(play.Subs.URL, c.file) {
			t.Errorf("%+v: subtitles from %+v", c, play.Subs)
		}
	}
	// A TV's takes no TrueHD or DTS. It gets another sound in the same language, but not a commentary, and otherwise the server's help.
	tv := Want{Can: []string{"everything", "simple sound", "no dolby vision"}}
	for want, all := range map[int][]sound{1: {{"eac3", "eng", ""}, {"ac3", "eng", ""}}, 4: {{"truehd", "eng", ""}, {"ac3", "fre", ""}, {"ac3", "eng", "Director's Commentary"}, {"ac3", "eng", ""}}, 0: {{"dts", "eng", ""}, {"ac3", "fre", ""}}} {
		if n, ok := tv.hear(all, 1); ok != (want > 0) || ok && n != want {
			t.Errorf("%+v: sound %d, %v", all, n, ok)
		}
	}
	if n, ok := (Want{Can: []string{"everything"}}).hear([]sound{{"truehd", "eng", ""}}, 1); n != 1 || !ok {
		t.Error("other players take every sound")
	}
	// Android's leaves styled subtitles to the page. The picture ones and those in files of their own are fine.
	for sub, own := range map[string]bool{"": true, "12": true, "13": false, "15": true} {
		play, err := p.Play(t.Context(), Want{ID: "7", Sub: sub, Can: []string{"everything", "simple subtitles"}, Draw: true})
		if err != nil || (play.Pick != nil) != own {
			t.Errorf("subtitles %q on Android: %v, %+v", sub, err, play)
		}
	}
	w.refuse = true
	if play, err := p.Play(t.Context(), Want{ID: "7", Can: []string{"everything"}}); err != nil || play.How != "convert" || play.Why != "Not enough bandwidth" {
		t.Errorf("a refused original: %v, %+v", err, play)
	}
	var s embySource
	json.Unmarshal([]byte(`{"DefaultAudioStreamIndex":3,"MediaStreams":[{"Type":"Subtitle","Index":0,"IsExternal":true},{"Type":"Video","Index":1},{"Type":"Audio","Index":2},{"Type":"Audio","Index":3},{"Type":"Subtitle","Index":4},{"Type":"Subtitle","Index":5}]}`), &s)
	for want, got := range map[Pick]*Pick{{2, 0}: s.pick(Want{}), {1, 2}: s.pick(Want{Audio: "2", Sub: "5"}), {2, 1}: s.pick(Want{Sub: "4"}), {1, 0}: s.pick(Want{Audio: "2", Sub: "0"})} {
		if *got != want {
			t.Errorf("wanted %+v, got %+v", want, *got)
		}
	}
}

// The media server lists every device it sees: one browser is one device, however often it plays something. Two plays still never share a conversion.
func TestSameDevice(t *testing.T) {
	w := newWorld(t)
	h := newHub()
	plex := &Plex{Connection{Type: "plex", URL: w.fake(w.plex, "X-Plex-Token"), Token: token, Trusted: true}}
	names := func(device string) (id, play, emby string) {
		_, p, err := h.StartPlay(t.Context(), plex, Want{ID: "7", Device: device, On: "windows"})
		if err != nil {
			t.Fatal(err)
		}
		x := plex.Headers(p.Device)
		who := (&EmbyFamily{Connection: Connection{Type: "jellyfin"}}).Headers(p.Device).Get("Authorization")
		if x.Get("X-Plex-Device-Name") != "Windows app" || strings.Contains(who, x.Get("X-Plex-Session-Identifier")) {
			t.Errorf("%v, %s", x, who)
		}
		return x.Get("X-Plex-Client-Identifier"), x.Get("X-Plex-Session-Identifier"), who
	}
	id, play, emby := names("one\"\r\n")
	id2, play2, emby2 := names("one\"\r\n")
	other, _, _ := names("two")
	if id != id2 || emby != emby2 || play == play2 || id == other || !validID.MatchString(id) {
		t.Errorf("%s %s, %s %s, %s", id, play, id2, play2, other)
	}
}

func TestScreens(t *testing.T) {
	for agent, want := range map[string][2]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MizlyDesktop/0.4.0":    {"Windows", "Windows app"},
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36":                       {"Chrome", "Website"},
		"Mozilla/5.0 (Linux; Android 16; SM-S938U) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Mobile Safari/537.36 MizlyApp/0.4.0": {"Chrome", "Android app"},
		"Mozilla/5.0 (Linux; Android 14; TV) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MizlyApp/0.4.0 TV":           {"Chrome", "Android TV app"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) MizlyApp/0.1.0+exo+home iOS":           {"Chrome", "iPhone app"},
	} {
		r := httptest.NewRequest("POST", "/api/play", nil)
		r.Header.Set("User-Agent", agent)
		h := (&Plex{}).Headers("ABC." + screenOf(r))
		if got := [2]string{h.Get("X-Plex-Platform"), h.Get("X-Plex-Device-Name")}; got != want {
			t.Errorf("%s: %v", agent, got)
		}
	}
}

func TestDeviceName(t *testing.T) {
	const galaxy = "Mozilla/5.0 (Linux; Android 16; SM-S948U Build/BP2A.250605.031; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/144.0.0.0 Mobile Safari/537.36 MizlyApp/0.8.1+exo+home"
	for _, c := range []struct{ agent, name, on, called, device, version, system string }{
		{galaxy, "Galaxy S26 Ultra", "android", "Galaxy S26 Ultra", "SM-S948U", "0.8.1", "16"},
		{galaxy, "Jay’s 📱S26", "android", "Jay's S26", "SM-S948U", "0.8.1", "16"},
		{galaxy, "", "android", "SM-S948U", "SM-S948U", "0.8.1", "16"},
		{"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Mobile Safari/537.36", "", "web", "Website", "Website", "", "10"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) MizlyApp/0.1.2+exo+home iOS", "", "ios", "iPhone app", "iPhone app", "0.1.2", "18.7"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MizlyDesktop/0.9.1", "Jay\"s\r\nX: PC?a=b.c~", "windows", "JaysX: PC?a=b.c~", "Windows app", "0.9.1", ""},
	} {
		device := "mizly-1~PLAY." + c.on + "?" + aboutDevice(c.agent, c.name)
		h := (&Plex{}).Headers(device)
		if got := [4]string{h.Get("X-Plex-Device-Name"), h.Get("X-Plex-Device"), h.Get("X-Plex-Version"), h.Get("X-Plex-Platform-Version")}; got != [4]string{c.called, c.device, c.version, c.system} {
			t.Errorf("%s: %q", c.agent, got)
		}
		if who, play := whoAndPlay(device); who != "mizly-1" || play != "PLAY" {
			t.Error(who, play)
		}
		if who := (&EmbyFamily{Connection: Connection{Type: "jellyfin"}}).Headers(device).Get("Authorization"); !strings.Contains(who, `Device="`+c.called+`", DeviceId="mizly-1"`) {
			t.Error(who)
		}
	}
}

// A server at home that Mizly can't reach is asked by way of the person's own app, and by nobody else's.
func TestRelay(t *testing.T) {
	w := newWorld(t)
	old := answerTime
	answerTime = 400 * time.Millisecond
	defer func() { answerTime = old }()
	const id = "e1-server"
	open := func(who string, answer func(path string) (int, string)) (asked chan string) {
		req, _ := http.NewRequestWithContext(t.Context(), "POST", w.base+"/api/relay", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "who", Value: who})
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(err, res)
		}
		asked = make(chan string, 50)
		lines := json.NewDecoder(res.Body)
		lines.Decode(&struct{}{})
		go func() {
			defer res.Body.Close()
			for {
				var q struct {
					Key, ID, Method, Path, Body string
					Tried                       []string
				}
				if lines.Decode(&q) != nil {
					return
				}
				if q.Key == "" {
					continue
				}
				if q.ID != id || !slices.Equal(q.Tried, []string{"http://127.0.0.1:1"}) {
					t.Error("asked for another server: ", q.ID)
				}
				asked <- q.Method + " " + q.Path + " " + q.Body
				w.call("member", map[bool]int{true: 200, false: 404}[who == "member"], "/api/relay/"+q.Key, object{}, "X-Status", "0") // only the one who was asked may answer
				status, body := answer(q.Path)
				w.call(who, map[bool]int{true: 200, false: 404}[who != "member"], "/api/relay/"+q.Key, json.RawMessage(body), "X-Status", fmt.Sprint(status), "X-Type", "application/json")
			}
		}()
		return asked
	}
	found := object{"found": []object{{"type": "emby", "address": "http://127.0.0.1:1", "id": id, "name": "Attic"}, {"type": "emby", "address": "http://127.0.0.1:2", "id": id}, {"type": "emby", "address": "http://127.0.0.1:3", "id": "x/../y"}}}
	var got struct {
		Near []struct{ Address, Name, ID string }
	}
	if w.json("owner", "/api/connect/near", found, &got); len(got.Near) != 0 {
		t.Errorf("without an app there is no way to it: %+v", got.Near)
	}
	add := object{"type": "emby", "address": "127.0.0.1:1", "home": id, "username": "jake", "password": "right"}
	if text := w.call("owner", 400, "/api/connect", add); !strings.Contains(string(text), "home address") {
		t.Errorf("says %s", text)
	}
	asked := open("owner", func(path string) (int, string) {
		if path == "/System/Info/Public" {
			return 200, `{"Id":"e1-server","ServerName":"Attic","Version":"4.9"}`
		}
		return 200, `{"AccessToken":"at-home","User":{"Id":"u1","Name":"jake"}}`
	})
	if w.json("owner", "/api/connect/near", found, &got); len(got.Near) != 1 || got.Near[0].Name != "Attic" || got.Near[0].ID != id {
		t.Errorf("with an app: %+v", got.Near)
	}
	w.call("owner", 200, "/api/connect", add)
	if len(w.saved) != 1 || w.saved[0].URL != "http://127-0-0-1-1."+id+atHome || w.saved[0].Name != "Attic" || w.saved[0].Token != "at-home" {
		t.Errorf("saved %+v", w.saved)
	}
	if first, then := <-asked, <-asked; first != "GET /System/Info/Public " || !strings.HasPrefix(then, "POST /Users/AuthenticateByName {") {
		t.Error("asked: ", first, then)
	}
	c := Connection{Type: "emby", URL: w.saved[0].URL, Token: token, Own: true, user: "owner"}
	if c.serverID(t.Context()) != id {
		t.Error("the server doesn't answer")
	}
	if at := (&Play{on: adapterFor(c), Entry: "/v?a=1"}).direct(t.Context()); at != "" {
		t.Error("a browser can't get there: ", at)
	}
	c.user = "member" // somebody else, whose own apps aren't in that home
	if c.serverID(t.Context()) != "" {
		t.Error("someone else's app was asked")
	}
}

// A film from a server that only answers at home arrives whole, whatever part of it the player asks for.
func TestStreamHome(t *testing.T) {
	film := make([]byte, piece*2+12345)
	for i := range film {
		film[i] = byte(i * 7 / 3)
	}
	app := &helper{asks: make(chan object), gone: make(chan struct{})}
	helpers.mu.Lock()
	helpers.open["viewer"] = []*helper{app}
	helpers.mu.Unlock()
	defer helpers.drop("viewer", app)
	go func() {
		for {
			select {
			case q := <-app.asks:
				var from, to int
				if fmt.Sscanf(q["headers"].(map[string]string)["Range"], "bytes=%d-%d", &from, &to); to-from >= piece {
					t.Error("a piece is too big: ", from, to)
				}
				to = min(to, len(film)-1)
				res := &http.Response{StatusCode: 206, Header: http.Header{"Content-Type": {"video/x-matroska"}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", from, to, len(film))}}, Body: io.NopCloser(bytes.NewReader(film[from : to+1]))}
				helpers.mu.Lock()
				waiting := helpers.asked[q["key"].(string)]
				helpers.mu.Unlock()
				waiting.answer <- res
			case <-app.gone:
				return
			}
		}
	}()
	c := &Connection{URL: "http://home.e1-server" + atHome, user: "viewer"}
	a := &App{hub: newHub()}
	for ask, want := range map[string][2]int{"": {0, len(film)}, "bytes=0-": {0, len(film)}, "bytes=100-199": {100, 200}, "bytes=5000000-": {5000000, len(film)}, "bytes=-500": {len(film) - 500, len(film)}, "bytes=0-99999999": {0, len(film)}} {
		r, w := httptest.NewRequest("GET", "/", nil), httptest.NewRecorder()
		r.Header.Set("Range", ask)
		if err := a.streamHome(w, r, c, "/Videos/7/stream", http.Header{}); err != nil {
			t.Fatal(ask, err)
		}
		if status := map[bool]int{true: 200, false: 206}[ask == ""]; w.Code != status || !bytes.Equal(w.Body.Bytes(), film[want[0]:want[1]]) || w.Header().Get("Content-Length") != fmt.Sprint(want[1]-want[0]) {
			t.Errorf("%q: %d, %d bytes, %v", ask, w.Code, w.Body.Len(), w.Header())
		}
	}
}

// A person is asked about once, however many requests come at the same time, and a change counts at once.
func TestVisitors(t *testing.T) {
	var v visitors
	var asked atomic.Int64
	role := "member"
	ask := func(context.Context) (*User, error) {
		asked.Add(1)
		time.Sleep(20 * time.Millisecond)
		return &User{ID: "jay", Role: role}, nil
	}
	var wait sync.WaitGroup
	for range 200 {
		wait.Go(func() {
			if u, err := v.find(t.Context(), "a", ask); err != nil || u.ID != "jay" {
				t.Error(u, err)
			}
		})
	}
	wait.Wait()
	if asked.Load() != 1 {
		t.Error("asked ", asked.Load(), " times")
	}
	role = "admin"
	v.forget("somebody else")
	if u, _ := v.find(t.Context(), "a", ask); u.Role != "member" {
		t.Error("forgot someone who had nothing to do with it")
	}
	v.forget("jay")
	if u, _ := v.find(t.Context(), "a", ask); u.Role != "admin" {
		t.Error("the change doesn't count")
	}
	out := func(context.Context) (*User, error) { return nil, errSignIn }
	v.leave("a") // signed out
	if _, err := v.find(t.Context(), "a", out); err != errSignIn {
		t.Error("still in after signing out")
	}
	if u, err := v.find(t.Context(), "a", ask); err != nil || u == nil {
		t.Error("a refusal was remembered")
	}
	gone, stop := context.WithCancel(t.Context())
	stop()
	v.leave("a")
	v.find(gone, "a", ask) // someone who hangs up doesn't spoil it for the next
	if u, err := v.find(t.Context(), "a", ask); err != nil || u.ID != "jay" {
		t.Error(u, err)
	}
}

func TestVideoRoom(t *testing.T) {
	h := newHub()
	now := time.Now()
	mbps := func(n int64) { h.flow.add(now, n*1e6/8*30) }
	watching, late := &Play{}, &Play{}
	if h.room() != "" || h.admit(watching) != nil {
		t.Error("there is room")
	}
	if mbps(videoMost * 7 / 10); h.room() != "low" || h.admit(&Play{}) != nil {
		t.Error("busy: ", h.room())
	}
	if mbps(videoMost); h.room() != "full" || h.admit(late) == nil || h.admit(watching) != nil {
		t.Error("full: ", h.room(), ", someone already watching must stay in")
	}
	if h.flow.add(now.Add(40*time.Second), 0) != 0 {
		t.Error("old video still counts")
	}
}

// Pictures go straight only with the person's own sign-in.
func TestPictures(t *testing.T) {
	own := func(kind, at string, mine bool) Adapter {
		return adapterFor(Connection{ID: kind + fmt.Sprint(mine), Type: kind, URL: at, Token: token, Own: mine})
	}
	alsoPublic = "media.test,plex.test"
	defer func() { alsoPublic = "" }()
	u := &User{all: sources{own("emby", "https://media.test/emby", true), own("plex", "https://plex.test", true), own("emby", "https://media.test", false), own("jellyfin", "http://192.168.1.2:8096", true), own("silo", "http://home.abcdef"+atHome, true)}}
	got, err := (&App{}).pictures(nil, httptest.NewRequest("GET", "/", nil), u)
	all := got.(object)["pictures"].(map[string]map[string]string)
	if err != nil || len(all) != 2 || len(all["embytrue"]) != len(pictureSizes) {
		t.Fatal(err, all)
	}
	if at, _ := url.Parse(all["embytrue"][""]); at.Path != "/emby/Items/"+pictureID+"/Images/Primary" || at.Query().Get("api_key") != token || at.Query().Get("maxWidth") != "300" {
		t.Error(at)
	}
	if at, _ := url.Parse(all["plextrue"]["wide"]); at.Query().Get("url") != "/library/metadata/"+pictureID+"/art" || at.Query().Get("X-Plex-Token") != token {
		t.Error(at)
	}
}

// Someone's own device asks and tells Plex itself. In the same home, Plex's limits for people away don't count.
func TestPlexHearsTheViewer(t *testing.T) {
	w := newWorld(t)
	c := Connection{ID: "P", Type: "plex", URL: w.fake(w.plex, "X-Plex-Token"), Token: token, Trusted: true, Own: true}
	alsoPublic = strings.TrimPrefix(c.URL, "http://")
	defer func() { alsoPublic = "" }()
	h := newHub()
	play := func(can ...string) object {
		answer, err := h.StartOwn(t.Context(), adapterFor(c), Want{ID: "7", Can: append(can, "everything", "home"), Device: "tv"})
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	answer := play()
	words, _ := answer["plex"].(object)
	line, _ := url.Parse(fmt.Sprint(words["timeline"]))
	if answer["base"] != c.URL || line.Path != "/:/timeline" || line.Query().Get("ratingKey") != "7" || line.Query().Get("X-Plex-Token") != token || line.Query().Get("X-Plex-Session-Identifier") == "" {
		t.Error("what the device should tell: ", answer["base"], line)
	}
	if file, _ := url.Parse(fmt.Sprint(answer["direct"])); file.Query().Get("X-Plex-Session-Identifier") != line.Query().Get("X-Plex-Session-Identifier") {
		t.Error("Plex would take these for two different films")
	}
	w.refuse = true // as for someone away from home
	if away := play(); away["how"] == "original" || away["why"] == "" {
		t.Error("away: ", away)
	}
	if near := play("near"); near["how"] != "original" || !strings.Contains(fmt.Sprint(near["plex"].(object)["ask"]), "/decision?") {
		t.Error("at home: ", near)
	}
	c.Own = false
	if shared := play("near"); shared["plex"] != nil {
		t.Error("a shared server's sign-in must stay here")
	}
}

func TestPlexAtHome(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/identity" {
			io.WriteString(rw, `{"MediaContainer":{"machineIdentifier":"plex-1234"}}`)
		} else if r.URL.Path == "/servers" && r.Header.Get("X-Plex-Token") == token {
			io.WriteString(rw, `{"MediaContainer":{"Server":[{"host":"192.168.1.9","port":32400,"machineIdentifier":"other"},{"host":"192.168.1.20","port":32400,"machineIdentifier":"plex-1234"}]}}`)
		}
	}))
	defer s.Close()
	got := (&Connection{Type: "plex", URL: s.URL, Token: token, Trusted: true, Own: true}).near(t.Context())
	if got["id"] != "plex-1234" || !slices.Contains(got["tried"].([]string), "http://192.168.1.20:32400") || slices.Contains(got["tried"].([]string), "http://192.168.1.9:32400") {
		t.Error(got)
	}
}

// A Plex server is kept with where it is in its own home, and can be added by way of an app there when nothing else works.
func TestPlexFromHome(t *testing.T) {
	const id = "0123456789abcdef"
	s := plexServer{Name: "Den", ClientIdentifier: id, AccessToken: "t", PublicAddress: "203.0.113.9", Connections: []plexAddress{
		{URI: "https://192-168-1-20.aabbcc.plex.direct:32400", Local: true}, {URI: "https://203-0-113-9.aabbcc.plex.direct:32400"}, {URI: "https://relay.example.com:8443", Relay: true}}}
	home := []string{"https://192-168-1-20.aabbcc.plex.direct:32400", "http://192.168.1.20:32400", "203.0.113.9"}
	if got := s.atHome(); !slices.Equal(got, home) {
		t.Error(got)
	}
	if c := (&Connection{URL: "https://nowhere.invalid", Home: home}); !c.sharesInternet(t.Context(), "203.0.113.9") || c.sharesInternet(t.Context(), "198.51.100.1") {
		t.Error("who shares their internet connection")
	}
	w := newWorld(t)
	app := &helper{asks: make(chan object), gone: make(chan struct{})}
	go func() {
		for {
			select {
			case q := <-app.asks:
				if q["type"] != "plex" || q["id"] != id || !slices.Equal(q["tried"].([]string), []string{"http://192.168.1.20:32400"}) {
					t.Error("asked: ", q)
				}
				helpers.mu.Lock()
				waiting := helpers.asked[q["key"].(string)]
				helpers.mu.Unlock()
				waiting.answer <- &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"MediaContainer":{"machineIdentifier":"` + id + `"}}`))}
			case <-app.gone:
				return
			}
		}
	}()
	u, nowhere := &User{ID: "traveler"}, func() (string, error) { return "", userError("nobody there") }
	at, _ := url.Parse(w.base)
	a := &App{auth: at, key: "key"}
	pin := func() *plexPin { return &plexPin{found: map[string]func() (string, error){id: nowhere}} }
	if err := a.addPlexServer(t.Context(), u, pin(), []plexServer{s}, id); err == nil {
		t.Error("added without a way to it")
	}
	saved := make(chan Connection, 1)
	auth := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var d struct{ Add Connection }
		json.NewDecoder(r.Body).Decode(&d)
		saved <- d.Add
		io.WriteString(rw, "{}")
	}))
	defer auth.Close()
	a.auth, _ = url.Parse(auth.URL)
	helpers.mu.Lock()
	helpers.open[u.ID] = []*helper{app}
	helpers.mu.Unlock()
	defer helpers.drop(u.ID, app)
	if err := a.addPlexServer(t.Context(), u, pin(), []plexServer{s}, id); err != nil {
		t.Fatal(err)
	}
	if got := <-saved; got.URL != "http://192-168-1-20-32400."+id+atHome || !slices.Equal(got.Home, home) {
		t.Errorf("%+v", got)
	}
}

// The page about Mizly has an address of its own, and the app isn't there.
func TestHomepage(t *testing.T) {
	files := t.TempDir()
	os.WriteFile(filepath.Join(files, "index.html"), []byte("one shelf"), 0o600)
	t.Setenv("HOMEPAGE", "mizly.test")
	t.Setenv("HOMEPAGE_FILES", files)
	page := httptest.NewServer((&App{}).routes())
	defer page.Close()
	get := func(host, path string) (int, string) {
		r, _ := http.NewRequest("GET", page.URL+path, nil)
		r.Host = host
		w, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Body.Close()
		b, _ := io.ReadAll(w.Body)
		return w.StatusCode, string(b)
	}
	for _, c := range []struct {
		host, path string
		status     int
		has        string
	}{{"mizly.test", "/", 200, "one shelf"}, {"mizly.test", "/ui.js", 404, ""}, {"app.mizly.test", "/", 200, "/ui.js"}} {
		if status, body := get(c.host, c.path); status != c.status || !strings.Contains(body, c.has) {
			t.Errorf("%s%s gave %d: %.80s", c.host, c.path, status, body)
		}
	}
}

func TestLibraryLooks(t *testing.T) {
	w := newWorld(t)
	w.plex["/library/sections/1/genre"] = plexBox("Directory", `{"key":"41","title":"Drama"},{"key":"7","title":"Crime"}`)
	w.plex["/library/sections/1/firstCharacter"] = plexBox("Directory", `{"key":"%23","title":"#","size":3},{"key":"A","title":"A","size":40},{"key":"D","title":"D","size":9}`)
	w.plex["/library/sections/1/all"] = plexBox("Metadata", `{"type":"movie","ratingKey":"7","title":"Film","addedAt":1700000000,"originallyAvailableAt":"1999-03-31","audienceRating":8.7}`)
	last := func() url.Values {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.seen[len(w.seen)-1].Query()
	}
	for _, x := range []struct{ ask, order, sent string }{
		{"server=P&id=1&kind=movie", "", "sort=titleSort type=1"},
		{"server=P&id=1&kind=movie&sort=added&unseen", "2023-11-14T22:13:20Z", "sort=addedAt:desc type=1 unwatched=1"},
		{"server=P&id=1&kind=show&sort=released&unseen", "1999-03-31", "sort=originallyAvailableAt:desc type=2 unwatchedLeaves=1"},
		{"server=P&id=1&kind=movie&sort=rating&genre=drama", "08.70", "genre=41 sort=audienceRating:desc type=1"},
		{"server=P&id=1&kind=movie&sort=made-up", "", "sort=titleSort type=1"},
		{"server=J&id=lib1&kind=show&sort=added&unseen&genre=Drama", "", "Filters=IsUnplayed Genres=Drama IncludeItemTypes=Series SortBy=DateCreated,SortName SortOrder=Descending"},
		{"server=E&id=lib1&kind=show", "", "IncludeItemTypes=Series SortBy=SortName SortOrder=Ascending"},
		{"server=P&id=1&kind=movie&from=d&start=60", "", "X-Plex-Container-Start=103 sort=titleSort type=1"},
		{"server=P&id=1&kind=movie&from=d&sort=rating", "08.70", "X-Plex-Container-Start=0 sort=audienceRating:desc type=1"},
		{"server=J&id=lib1&kind=movie&from=d", "", "IncludeItemTypes=Movie NameStartsWithOrGreater=D SortBy=SortName SortOrder=Ascending"},
		{"server=J&id=lib1&kind=movie&from=../", "", "IncludeItemTypes=Movie SortBy=SortName SortOrder=Ascending"},
	} {
		var got struct{ Items []Card }
		w.json("owner", "/api/library?"+x.ask, nil, &got)
		if len(got.Items) != 1 || got.Items[0].Order != x.order {
			t.Errorf("%s: %+v", x.ask, got.Items)
		}
		sent := []string{}
		for _, name := range []string{"Filters", "Genres", "IncludeItemTypes", "NameStartsWithOrGreater", "SortBy", "SortOrder", "X-Plex-Container-Start", "genre", "sort", "type", "unwatched", "unwatchedLeaves"} {
			if q := last(); q.Has(name) && (name != "X-Plex-Container-Start" || strings.Contains(x.ask, "from")) {
				sent = append(sent, name+"="+q.Get(name))
			}
		}
		if got := strings.Join(sent, " "); got != x.sent {
			t.Errorf("%s sent %s", x.ask, got)
		}
	}
	if got := string(w.call("owner", 200, "/api/library?server=P&id=1&kind=movie&genre=Western", nil)); !strings.Contains(got, `"items":[]`) {
		t.Error(got)
	}
	if got := string(w.call("owner", 200, "/api/genres?server=P&id=1&kind=movie", nil)); !strings.Contains(got, `["Drama","Crime"]`) {
		t.Error(got)
	}
	w.call("owner", 400, "/api/genres?server=P&id=../1&kind=movie", nil)
	genres, letters := 0, 0
	w.mu.Lock()
	for _, at := range w.seen {
		if strings.HasSuffix(at.Path, "/genre") {
			genres++
		}
		if strings.HasSuffix(at.Path, "/firstCharacter") {
			letters++
		}
	}
	w.mu.Unlock()
	if genres != 1 || letters != 1 {
		t.Errorf("Plex was asked %d times for the genres and %d times for the letters", genres, letters)
	}
}

func TestServersTurnedOff(t *testing.T) {
	w := newWorld(t)
	var got struct {
		Servers   int
		Libraries []Library
		Errors    []Problem
	}
	w.json("owner", "/api/home?off=D,R,S,made-up", nil, &got)
	if got.Servers != 6 || len(got.Errors) > 0 || slices.ContainsFunc(got.Libraries, func(l Library) bool { return l.Server == "S" }) || !slices.ContainsFunc(got.Libraries, func(l Library) bool { return l.Server == "J" }) {
		t.Errorf("%+v", got)
	}
}

// What a title's page needs is asked for at the same time: each of these only answers once the other question is there too.
func TestAtOnce(t *testing.T) {
	both := func(paths ...string) func(path string) {
		var mu sync.Mutex
		seen, all := map[string]bool{}, make(chan struct{})
		return func(path string) {
			for _, p := range paths {
				if strings.HasSuffix(path, p) {
					mu.Lock()
					if !seen[p] && len(seen) == len(paths)-1 {
						close(all)
					}
					seen[p] = true
					mu.Unlock()
					select {
					case <-all:
					case <-time.After(time.Second):
						t.Error(path, " waits for the others")
					}
				}
			}
		}
	}
	meet := both("/LocalTrailers", "/Episodes")
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meet(r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/LocalTrailers"):
			io.WriteString(w, `[{"Id":"t1"}]`)
		case strings.HasSuffix(r.URL.Path, "/Episodes"):
			io.WriteString(w, `{"Items":[{"Id":"e1","Name":"One"}]}`)
		default:
			io.WriteString(w, `{"Items":[{"Id":"s1","Type":"Series","Name":"Nice","LocalTrailerCount":1}]}`)
		}
	}))
	defer jelly.Close()
	i, err := adapterFor(Connection{Type: "jellyfin", URL: jelly.URL, Trusted: true}).Item(t.Context(), "s1")
	if err != nil || len(i.Episodes) != 1 || i.Trailer == nil || i.Trailer.ID != "t1" {
		t.Errorf("%+v %v", i, err)
	}
	meetToo := both("/s1", "/allLeaves")
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/metadata/m1" {
			meetToo(r.URL.Path)
		}
		if strings.HasSuffix(r.URL.Path, "/allLeaves") {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"e1","type":"episode","title":"One"}]}}`)
			return
		}
		io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"s1","type":"`+map[bool]string{true: "movie", false: "show"}[strings.HasSuffix(r.URL.Path, "m1")]+`","title":"Nice"}]}}`)
	}))
	defer plex.Close()
	p := adapterFor(Connection{Type: "plex", URL: plex.URL, Trusted: true})
	if i, err := p.Item(asShow(t.Context()), "s1"); err != nil || len(i.Episodes) != 1 {
		t.Errorf("%+v %v", i, err)
	}
	if i, err := p.Item(asShow(t.Context()), "m1"); err != nil || i.Kind != "movie" || len(i.Episodes) != 0 { // the page was wrong about it
		t.Errorf("%+v %v", i, err)
	}
}

// Only the question for how many there are has the media server count them.
func TestCounting(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("EnableTotalRecordCount") == "true" {
			io.WriteString(w, `{"Items":[],"TotalRecordCount":4321}`)
			return
		}
		io.WriteString(w, `{"Items":[{"Id":"m1","Type":"Movie","Name":"Film"}],"TotalRecordCount":0}`)
	}))
	defer s.Close()
	for _, kind := range []string{"jellyfin", "emby"} {
		on := adapterFor(Connection{Type: kind, URL: s.URL, Trusted: true})
		if n, err := on.Count(t.Context(), "1", "movie", Look{}); n != 4321 || err != nil {
			t.Error(kind, n, err)
		}
		if items, err := on.Items(t.Context(), "1", "movie", Look{}, 0, 60); len(items) != 1 || err != nil {
			t.Error(kind, items, err)
		}
	}
}

func TestPacked(t *testing.T) {
	packs = true
	defer func() { packs = false }()
	long := strings.Repeat("a library ", 1000)
	h := handler(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if r.URL.Path == "/short" {
			return object{"a": "b"}, nil
		}
		return object{"a": long}, nil
	})
	for _, x := range []struct {
		path, takes string
		packed      bool
	}{{"/long", "gzip, br", true}, {"/long", "", false}, {"/short", "gzip", false}} {
		r, w := httptest.NewRequest("GET", x.path, nil), httptest.NewRecorder()
		r.Header.Set("Accept-Encoding", x.takes)
		h.ServeHTTP(w, r)
		var from io.Reader = w.Body
		if size := w.Body.Len(); x.packed {
			if size > 1000 {
				t.Errorf("still %d bytes", size)
			}
			from, _ = gzip.NewReader(w.Body)
		}
		var got struct{ A string }
		if err := json.NewDecoder(from).Decode(&got); err != nil || got.A == "" || (w.Header().Get("Content-Encoding") == "gzip") != x.packed {
			t.Errorf("%+v: %v %v", x, w.Header(), err)
		}
	}
}

func TestIdle(t *testing.T) {
	idle, slow := idleMost, readMost
	idleMost, readMost = 100*time.Millisecond, 200*time.Millisecond
	defer func() { idleMost, readMost = idle, slow }()
	s := httptest.NewUnstartedServer(nil)
	s.Config = newServer(handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		var d object
		if err := read(w, r, &d); err != nil {
			return nil, err
		}
		time.Sleep(3 * readMost) // a slow answer is fine
		return d, r.Context().Err()
	}))
	s.Start()
	defer s.Close()
	for _, x := range []struct {
		body, says string
		long       int
	}{{`{"a":1}`, "200", 7}, {`{"a":`, "400", 7}} { // the second never sends the rest
		c, err := net.Dial("tcp", s.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(c, "POST / HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", x.long, x.body)
		raw, err := io.ReadAll(c) // until the server hangs up
		if err != nil || !strings.HasPrefix(string(raw), "HTTP/1.1 "+x.says) {
			t.Errorf("%s: %.60q %v", x.body, raw, err)
		}
	}
}

// The statistics are only written again once there's something new in them.
func TestWear(t *testing.T) {
	was := keepEvery
	keepEvery = 5 * time.Millisecond
	defer func() { keepEvery = was }()
	h, file := newHub(), filepath.Join(t.TempDir(), "busy.json")
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { h.remember(ctx, file); close(done) }()
	exists := func() bool { _, err := os.Stat(file); return err == nil }
	until := func(want bool) bool {
		for range 200 {
			if exists() == want {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
	if !until(true) {
		t.Fatal("nothing was written")
	}
	os.Remove(file)
	if time.Sleep(60 * time.Millisecond); exists() {
		t.Error("it was written again without news")
	}
	h.carried.Add(100)
	if !until(true) {
		t.Error("news wasn't written")
	}
	stop()
	<-done
}

// Without a host nobody could go on, so someone who's still here becomes it, and gets the key to choose something.
func TestNewHost(t *testing.T) {
	gone, ann, bo := &member{name: "Gone"}, &member{name: "Ann", streams: 1}, &member{name: "Bo", streams: 1}
	r := &Room{host: "key", members: []*member{gone, ann, bo}}
	r.inherit()
	r.inherit()
	if gone.host || !ann.host || bo.host {
		t.Error("the one who has been here longest")
	}
	if r.view(ann).(object)["key"] != "key" || r.view(bo).(object)["key"] != nil {
		t.Error("only the new host gets the key")
	}
}

// A connection that breaks is a server out of reach, which the player waits for. Nonsense isn't.
func TestHungUp(t *testing.T) {
	for how, want := range map[string]string{"at once": "Couldn't reach", "half way": "Couldn't reach", "nonsense": "Unexpected answer", "nothing": "Unexpected answer"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			switch how {
			case "at once":
				c, _, _ := w.(http.Hijacker).Hijack()
				c.Close()
			case "half way":
				w.Header().Set("Content-Length", "100")
				io.WriteString(w, `{"a":`)
				panic(http.ErrAbortHandler)
			case "nonsense":
				io.WriteString(w, "<html>")
			}
		}))
		var out object
		if err := fetch(t.Context(), anywhere, "GET", s.URL, nil, nil, &out); err == nil || !strings.HasPrefix(explain(err), want) {
			t.Errorf("%s: %v: %s", how, err, explain(err))
		}
		s.Close()
	}
}
