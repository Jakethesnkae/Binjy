package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestFindSubs(t *testing.T) {
	var asked []string
	policy, status := `{"EnableSubtitleManagement":true}`, 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.String())
		w.WriteHeader(status)
		switch {
		case strings.HasPrefix(r.URL.Path, "/Users/"):
			io.WriteString(w, `{"Policy":`+policy+`}`)
		case r.URL.Path == "/Items":
			io.WriteString(w, `{"Items":[{"Id":"7","MediaSources":[{"Id":"file 1"}]}]}`)
		case strings.HasPrefix(r.URL.Path, "/library/"):
			io.WriteString(w, `{"MediaContainer":{"Stream":[{"key":"/library/streams/12","codec":"srt","title":"Film.srt","providerTitle":"OpenSubtitles","perfectMatch":"1","hearingImpaired":true},{"key":"/../prefs","title":"no"}]}}`)
		default:
			io.WriteString(w, `[{"Id":"os_1/2?x","Name":"Film.srt","ProviderName":"Open Subtitles","IsHashMatch":true}]`)
		}
	}))
	defer s.Close()
	u := &User{}
	for _, kind := range []string{"plex", "jellyfin", "emby", "silo", "theirs"} {
		c := Connection{ID: kind, Name: kind, Type: kind, URL: s.URL, Token: token, UserID: "u1", Trusted: true, Own: kind != "theirs"}
		if kind == "theirs" {
			c.Type = "plex"
		}
		u.all = append(u.all, adapterFor(c))
	}
	find := func(q string) (string, error) {
		asked = nil
		got, err := (&App{}).findSubs(nil, httptest.NewRequest("GET", "/?"+q, nil), u)
		return fmt.Sprint(got), err
	}
	add := func(server, id, found string) error {
		asked = nil
		r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"server":%q,"id":%q,"found":%q}`, server, id, found)))
		r.Header.Set("Content-Type", "application/json")
		_, err := (&App{}).addSub(httptest.NewRecorder(), r, u)
		return err
	}
	may := func(server string) bool { got, _ := find("server=" + server); return got == "map[may:true]" }

	if !may("plex") || !may("jellyfin") || !may("emby") || may("theirs") {
		t.Error("who may look")
	}
	if policy = `{"IsAdministrator":true}`; !may("jellyfin") || may("silo") {
		t.Error("an admin may, but Silo has no such thing")
	}
	if policy = `{}`; may("jellyfin") || may("emby") {
		t.Error("not allowed by the owner")
	}

	plexAdd := url.Values{"key": {"/library/streams/12"}, "codec": {"srt"}, "language": {"fre"}, "providerTitle": {"OpenSubtitles"}}.Encode()
	for _, c := range []struct{ server, id, look, add string }{
		{"plex", plexAdd, "GET /library/metadata/7/subtitles?forced=0&hearingImpaired=0&language=fr", "PUT /library/metadata/7/subtitles?" + plexAdd},
		{"jellyfin", "os_1/2?x", "GET /Items/7/RemoteSearch/Subtitles/fre", "POST /Items/7/RemoteSearch/Subtitles/os_1%2F2%3Fx"},
		{"emby", "os_1/2?x", "GET /Items/7/RemoteSearch/Subtitles/fre?MediaSourceId=file+1", "POST /Items/7/RemoteSearch/Subtitles/os_1%2F2%3Fx?MediaSourceId=file+1"},
	} {
		got, err := find("server=" + c.server + "&id=7&lang=fre")
		if err != nil || !strings.Contains(got, "{"+c.id+" Film.srt") || strings.Contains(got, "prefs") || asked[len(asked)-1] != c.look {
			t.Errorf("%s: %s %v %q", c.server, got, err, asked)
		}
		if err := add(c.server, "7", c.id); err != nil || asked[len(asked)-1] != c.add {
			t.Errorf("%s: %v %q", c.server, err, asked)
		}
	}

	for _, bad := range []string{"server=theirs&id=7&lang=eng", "server=plex&id=7&lang=../x", "server=plex&id=../7&lang=eng"} {
		if _, err := find(bad); err == nil || len(asked) > 0 {
			t.Errorf("taken: %s", bad)
		}
	}
	for _, bad := range [][3]string{{"theirs", "7", plexAdd}, {"plex", "7", "key=/library/sections/1"}, {"plex", "../7", plexAdd}, {"jellyfin", "", "x"}, {"jellyfin", "7", ""}} {
		if add(bad[0], bad[1], bad[2]) == nil || slices.ContainsFunc(asked, func(a string) bool { return !strings.HasPrefix(a, "GET") }) {
			t.Errorf("taken: %q", bad)
		}
	}
	if status = 403; !strings.Contains(fmt.Sprint(add("jellyfin", "7", "x")), "owner can allow it") {
		t.Error("a refusal must be said")
	}
}
