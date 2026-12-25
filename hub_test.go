package main

// Runs the real routes against fake media servers and a fake sign-in service.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const token = "tok-secret"

var video = bytes.Repeat([]byte("0123456789abcdef"), 640)

const jfItem = `{"Id":"e1","Type":"Episode","Name":"Pilot","SeriesName":"Show","SeriesId":"s1","ParentIndexNumber":1,"IndexNumber":2,"RunTimeTicks":200,
"MediaSources":[{"Id":"e1","DefaultAudioStreamIndex":1,"MediaStreams":[{"Type":"Audio","Index":1,"DisplayTitle":"Japanese"},{"Type":"Subtitle","Index":3,"DisplayTitle":"English"}]}]}`

func plexFilm(id, container string) string {
	return fmt.Sprintf(`{"type":"movie","ratingKey":"%s","title":"Film","year":1999,"viewOffset":25000,"duration":100000,"Media":[{"container":"%s","videoCodec":"h264","audioCodec":"aac",
"Part":[{"id":5,"key":"/library/parts/5/1/file.mp4","Stream":[{"streamType":2,"id":11,"displayTitle":"English","selected":true},{"streamType":3,"id":12,"displayTitle":"English subs"}]}]}]}`, id, container)
}
func plexBox(kind, inner string) string { return `{"MediaContainer":{"` + kind + `":[` + inner + `]}}` }

func jellyfin() map[string]string {
	return map[string]string{
		"/Library/VirtualFolders":   `[{"Name":"Anime","ItemId":"lib1","CollectionType":"tvshows"},{"Name":"Music","ItemId":"m","CollectionType":"music"}]`,
		"/Sessions":                 `[{"UserName":"ann","Client":"Web","NowPlayingItem":` + jfItem + `,"PlayState":{"PositionTicks":50,"IsPaused":true}},{"UserName":"idle"}]`,
		"/Items":                    `{"Items":[` + jfItem + `]}`,
		"/Items/e1/Images/Primary":  "poster",
		"/Items/e1/Images/Backdrop": "wide",
		"/Items/e1/PlaybackInfo":    `{"PlaySessionId":"ps","MediaSources":[{"Id":"e1","TranscodingUrl":"/videos/e-1/master.m3u8?ApiKey=` + token + `"}]}`,
		"/videos/e-1/master.m3u8":   "#EXTM3U\n#EXT-X-MAP:URI=\"/videos/e-1/init.mp4\"\nmain.m3u8?ApiKey=" + token + "\n/videos/e-1/abs.m3u8\n",
		"/videos/e-1/hls1/0.ts":     string(video),
		"/Videos/ActiveEncodings":   "",
		"/api/v2/admin/sessions":    `{"items":[{"media_title":"Movie","media_type":"movie","username":"bob","position_seconds":30,"file_duration":60}]}`,
	}
}

func plexRoutes() map[string]string {
	return map[string]string{
		"/library/sections":           plexBox("Directory", `{"key":"1","title":"Movies","type":"movie"},{"key":"2","title":"Photos","type":"photo"}`),
		"/status/sessions":            `{"MediaContainer":{"size":0}}`,
		"/library/sections/1/all":     plexBox("Metadata", plexFilm("7", "mp4")),
		"/library/metadata/7":         plexBox("Metadata", plexFilm("7", "mp4")),
		"/library/metadata/8":         plexBox("Metadata", plexFilm("8", "mkv")),
		"/hubs/search":                plexBox("Hub", `{"type":"movie","Metadata":[`+plexFilm("7", "mp4")+`]}`),
		"/hubs/continueWatching":      plexBox("Hub", `{"title":"Continue Watching","Metadata":[{"type":"episode","ratingKey":"9","title":"Pilot","grandparentTitle":"Show","grandparentRatingKey":"3","parentIndex":1,"index":2}]}`),
		"/hubs/promoted":              plexBox("Hub", `{"title":"Holiday List","Metadata":[`+plexFilm("7", "mp4")+`]},{"title":"Songs","Metadata":[{"type":"album","ratingKey":"4"}]},{"title":"New Seasons","Metadata":[{"type":"season","ratingKey":"5","parentRatingKey":"3","title":"Season 1","parentTitle":"Show"}]}`),
		"/library/parts/5":            "",
		"/library/parts/5/1/file.mp4": string(video),
		plexTranscode + "decision":    `{"MediaContainer":{"generalDecisionCode":1001}}`,
		plexTranscode + "start.m3u8":  "#EXTM3U\n",
		plexTranscode + "ping":        "",
		plexTranscode + "stop":        "",
	}
}

type world struct {
	t    *testing.T
	base string
	plex map[string]string
	mu   sync.Mutex
	seen []*url.URL
}

func (w *world) fake(routes map[string]string, header string) string {
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.seen = append(w.seen, r.URL)
		if strings.HasPrefix(r.URL.Path, "/api/v2") {
			header = "Authorization"
		}
		body, ok := routes[r.URL.Path]
		switch {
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
	w := &world{t: t, plex: plexRoutes()}
	thief := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect followed, headers sent: %v", r.Header)
	}))
	redirect := httptest.NewServer(http.RedirectHandler(thief.URL, 302))
	auth := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("who")
		switch {
		case r.URL.Path == "/internal/people":
			io.WriteString(rw, `{"people":[]}`)
		case r.URL.Path != "/internal/session":
			fmt.Fprintf(rw, `{"path":%q,"ip":%q}`, r.URL.Path, r.Header.Get("X-Client-Ip"))
		case c != nil && (c.Value == "owner" || c.Value == "member"):
			fmt.Fprintf(rw, `{"id":"1","name":"x","role":%q}`, c.Value)
		default:
			io.WriteString(rw, "null")
		}
	}))
	silo := w.fake(jellyfin(), "Authorization")
	raw, _ := json.Marshal([]object{
		{"name": "P", "type": "plex", "url": w.fake(w.plex, "X-Plex-Token"), "token": token},
		{"name": "J", "type": "jellyfin", "url": w.fake(jellyfin(), "Authorization") + "/", "token": token},
		{"name": "E", "type": "emby", "url": w.fake(jellyfin(), "X-Emby-Token"), "token": token},
		{"name": "S", "type": "silo", "url": silo, "admin_url": silo, "token": token},
		{"name": "down", "type": "plex", "url": "http://127.0.0.1:9", "token": token},
		{"name": "redir", "type": "jellyfin", "url": redirect.URL, "token": token}})
	servers, err := loadServers(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	at, _ := url.Parse(auth.URL)
	app := httptest.NewServer((&App{hub: newHub(servers), auth: at}).routes())
	w.base = app.URL
	t.Cleanup(func() { app.Close(); auth.Close(); redirect.Close(); thief.Close() })
	return w
}

// call sends a request as who ("" for a guest), checks the status, and checks that no token gets out.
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
	for _, p := range []string{"/api/home", "/api/library?server=0&id=1&kind=movie", "/api/item?server=0&id=7", "/api/search?q=a", "/api/activity", "/api/people", "/poster?server=1&id=e1"} {
		w.call("", 401, p, nil)
		w.call("stranger", 401, p, nil)
	}
	for _, p := range []string{"/api/play", "/api/room/new"} {
		w.call("", 401, p, object{"server": 0, "id": "7"})
	}
	w.call("", 401, "/api/people", object{"invite": "x"})
	for _, p := range []string{"/api/activity", "/api/people"} {
		w.call("member", 403, p, nil)
		w.call("owner", 200, p, nil)
	}
	w.call("member", 403, "/api/people", object{"invite": "x"})
	w.call("", 404, "/internal/people", nil) // the sign-in service's own routes are not reachable
	w.call("", 404, "/internal/session", nil)
	if got := string(w.call("", 200, "/api/auth/x", nil, "X-Client-Ip", "6.6.6.6", "X-Forwarded-For", "6.6.6.6")); !strings.Contains(got, `"ip":"127.0.0.1"`) {
		t.Error("a caller chose its own address for rate limits: ", got)
	}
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
	if want := []string{"P Continue Watching", "P Holiday List", "P New Seasons", "J Recently Added in Anime", "E Recently Added in Anime", "S Recently Added in Anime"}; !slices.Equal(rows, want) {
		t.Errorf("rows: %v", rows)
	}
	if !slices.Equal(failed, []string{"down", "redir"}) || len(home.Libraries) != 4 {
		t.Errorf("failed %v, libraries %v", failed, home.Libraries)
	}
	if got, want := home.Rows[3].Items[0], (Card{"e1", "episode", "Show", "Pilot", "S1 E2", 0, "s1", 1, "J"}); got != want {
		t.Errorf("%+v", got)
	}
	if home.Rows[2].Items[0].ID != "3" || home.Rows[1].Items[0].Percent != 25 {
		t.Error("a season must open its show, and progress must show")
	}
	w.mu.Lock()
	delete(w.plex, "/hubs/continueWatching")
	delete(w.plex, "/hubs/promoted")
	w.mu.Unlock()
	w.json("member", "/api/home", nil, &home)
	if home.Rows[0].Title != "Recently Added in Movies" {
		t.Error("older Plex servers must fall back to recently added")
	}
	var item Item
	w.json("member", "/api/item?server=1&id=e1", nil, &item)
	if !item.Audio[0].Default || item.Subs[0] != (Track{"3", "English", false}) || item.Episodes == nil {
		t.Errorf("%+v", item)
	}
	var list struct{ Items []Watching }
	w.json("member", "/api/search?q=film", nil, &list)
	if len(list.Items) != 4 {
		t.Error("search found", len(list.Items))
	}
	w.json("owner", "/api/activity", nil, &list)
	if len(list.Items) != 3 || list.Items[0].Percent != 25 || !list.Items[0].Paused || list.Items[2].User != "bob" {
		t.Errorf("%+v", list.Items)
	}
	if string(w.call("member", 200, "/poster?server=1&id=e1", nil)) != "poster" || string(w.call("member", 200, "/poster?server=1&id=e1&wide=1", nil)) != "wide" {
		t.Error("wrong picture")
	}
	for _, bad := range []string{"server=1&id=../x", "server=1&id=a%2Fb", "server=1&id=a%3Fb", "server=99&id=1", "server=x&id=1", "server=1&id="} {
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
	w.json("member", "/api/play", object{"server": 0, "id": "7"}, &p)
	if got := w.call("", 206, p.URL, nil, "Range", "bytes=5-9"); p.HLS || !bytes.Equal(got, video[5:10]) {
		t.Errorf("an mp4 must be sent as is, with seeking: %q", got)
	}
	w.call("", 404, "/play/"+p.Play+"/library/metadata/7", nil)

	w.json("member", "/api/play", object{"server": 0, "id": "8", "sub": "12"}, &p)
	w.call("", 200, p.URL+"?path=/library/metadata/999", nil)
	if q := w.seen[len(w.seen)-1].Query(); !p.HLS || q.Get("path") != "/library/metadata/8" || q.Get("subtitles") != "burn" {
		t.Errorf("a guest pointed a play at another title: %v", q)
	}
	w.call("", 200, "/api/ping/"+p.Play, object{})

	w.json("member", "/api/play", object{"server": 1, "id": "e1", "audio": "1", "sub": "3"}, &p)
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
	w.call("member", 400, "/api/play", object{"server": 1, "id": "../x"})
	w.call("member", 400, "/api/play", object{"server": 1, "id": "e1", "audio": "x"})
}

func TestRooms(t *testing.T) {
	w := newWorld(t)
	var made struct{ Room string }
	w.json("member", "/api/room/new", object{"server": 1, "id": "e1", "title": "Show"}, &made)
	say := func(id, name string, set any) object {
		return object{"room": made.Room, "member": id, "name": name, "set": set}
	}
	var state struct {
		Playing bool
		Pos     float64
		Members []string
	}
	w.json("", "/api/room", say("1", "Ann", object{"playing": true, "pos": 40}), &state)
	w.json("", "/api/room", say("2", " ", nil), &state)
	if !state.Playing || state.Pos < 40 || state.Pos > 41 || !slices.Equal(state.Members, []string{"Ann", "Guest"}) {
		t.Errorf("%+v", state)
	}
	w.call("", 200, "/api/room", say("2", "Bob", object{"playing": false, "pos": 50}))
	w.json("", "/api/room", say("1", "Ann", nil), &state)
	if state.Playing || state.Pos != 50 {
		t.Errorf("%+v", state)
	}
	var p started
	w.json("", "/api/room/play", object{"room": made.Room, "server": 0, "id": "7"}, &p)
	if !strings.Contains(p.URL, "/videos/e-1/") {
		t.Error("a guest must only get the room's own title")
	}
	w.call("", 404, "/api/room/play", object{"room": "guess"})
	w.call("", 404, "/api/room", object{"room": "guess", "member": "1", "name": "x"})
	w.call("", 400, "/api/room", say("1", "Ann", object{"playing": true, "pos": -1}))
	w.call("", 400, "/api/room", say("1", "Ann", nil), "Content-Type", "text/plain")
}

func TestConfig(t *testing.T) {
	for _, bad := range []string{"", "[]", "nope", `[{"name":"x","type":"kodi","url":"http://a","token":"t"}]`, `[{"name":"x","type":"silo","url":"http://a","token":"t"}]`, `[{"name":"x","type":"plex","url":"a","token":"t"}]`} {
		if _, err := loadServers(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}
