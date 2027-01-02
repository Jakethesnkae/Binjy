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
