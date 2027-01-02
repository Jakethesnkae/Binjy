package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Of a title with two files, the one that was chosen is the one that's described and played.
func TestVersions(t *testing.T) {
	asked := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/library/metadata/") {
			w.Write([]byte(`{"MediaContainer":{"Metadata":[{"ratingKey":"7","type":"movie","title":"Two","Media":[
				{"width":3840,"height":2160,"bitrate":50000,"videoCodec":"hevc","Part":[{"id":1,"key":"/a.mkv"}]},
				{"width":1920,"height":1080,"bitrate":8000,"videoCodec":"h264","container":"mp4","title":"Extended","Part":[{"id":2,"key":"/b.mp4"}]}]}]}}`))
			return
		}
		asked = r.URL.Query().Get("mediaIndex")
		w.Write([]byte(`{"MediaContainer":{"generalDecisionCode":1000}}`))
	}))
	defer server.Close()
	p := adapterFor(Connection{ID: "x", Type: "plex", URL: server.URL, Token: "t", Trusted: true, Own: true}).(*Plex)
	i, err := p.Item(context.Background(), "7")
	if err != nil || len(i.Versions) != 2 || i.Version != "" || i.File.Width != 3840 || i.Versions[1].Name != "Extended" {
		t.Fatalf("%v %+v", err, i)
	}
	if i, err = p.Item(aboutFile(context.Background(), "1"), "7"); err != nil || i.Version != "1" || i.File.Width != 1920 || i.Versions[0].Width != 3840 {
		t.Fatalf("the second file: %v %+v", err, i)
	}
	play, err := p.Play(context.Background(), Want{ID: "7", File: "1", Can: []string{"everything"}, Device: "a~b.web"})
	if err != nil || !strings.HasPrefix(play.Entry, "/b.mp4") || asked != "1" {
		t.Errorf("plays %+v, and asked Plex about %q: %v", play, asked, err)
	}
	if play, err = p.Play(context.Background(), Want{ID: "7", File: "9", Can: []string{"everything"}, Device: "a~b.web"}); err != nil || !strings.HasPrefix(play.Entry, "/a.mkv") || asked != "0" {
		t.Errorf("a file that's gone: %+v %q %v", play, asked, err)
	}
}

// Home asks for the rows of the libraries it knew, and again when those are different now.
func TestHomeLibraries(t *testing.T) {
	name := "Movies"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/UserViews" && name != "":
			w.Write([]byte(`{"Items":[{"Id":"` + name + `","Name":"` + name + `","CollectionType":"movies"}]}`))
		case r.URL.Path == "/UserItems/Resume":
			w.Write([]byte(`{"Items":[{"Id":"1","Type":"Movie","Name":"Half"}]}`))
		case r.URL.Query().Get("ParentId") != "":
			w.Write([]byte(`{"Items":[{"Id":"2","Type":"Movie","Name":"In ` + r.URL.Query().Get("ParentId") + `"}]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	on := sources{adapterFor(Connection{ID: "h", Type: "jellyfin", URL: server.URL, Token: "t", UserID: "u", Trusted: true, Own: true})}
	for _, now := range []string{"Movies", "Movies", "Films", "", ""} {
		name = now
		rows, want := on.Home(context.Background())["rows"].([]Row), "Continue Watching"
		got := ""
		for _, r := range rows {
			got += r.Title + "," + r.Items[0].Title + ";"
		}
		want += ",Half;"
		if now != "" {
			want += "Recently Added in " + now + ",In " + now + ";"
		}
		if got != want {
			t.Errorf("with %q it gives %s", now, got)
		}
	}
}

// A download is of the file that was chosen.
func TestDownloadVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"MediaContainer":{"Metadata":[{"ratingKey":"7","type":"movie","Media":[{"Part":[{"key":"/a.mkv"}]},{"Part":[{"key":"/b.mkv"}]}]}]}}`))
	}))
	defer server.Close()
	for kind, want := range map[string]string{"plex": "/b.mkv?download=1", "jellyfin": "/Items/1/Download", "emby": "/Items/7/Download?mediaSourceId=1"} {
		on := adapterFor(Connection{ID: "x", Type: kind, URL: server.URL, Token: "t", UserID: "u", Trusted: true, Own: true})
		if got, err := on.Original(aboutFile(context.Background(), "1"), "7"); err != nil || got != server.URL+want {
			t.Errorf("%s: %s %v", kind, got, err)
		}
	}
}
