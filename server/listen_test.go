package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A phone that scanned the code gets this film's sound and nothing else, and the media server remembers nothing of it.
func TestListen(t *testing.T) {
	if len(ownIPs()) == 0 {
		t.Skip("this machine has no home network")
	}
	call, server, told, a := castHome(t)
	web := httptest.NewServer(http.HandlerFunc(a.earsDoor)) // the way in for phones, without needing a home network
	defer web.Close()
	ask := func(method, path, body string) (int, string) {
		r, _ := http.NewRequest(method, web.URL+path, strings.NewReader(body))
		if r.Header.Set("Content-Type", "application/json"); body == "" {
			r.Header.Del("Content-Type")
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	say := func(more object) (got struct {
		Key    string
		People int
		Now    float64
		Over   bool
	}) {
		body := object{"server": server, "id": "e1", "at": 40, "rate": 1}
		for k, v := range more {
			body[k] = v
		}
		if err := json.Unmarshal([]byte(call(200, "/api/listen", body)), &got); err != nil {
			t.Fatal(err)
		}
		return
	}
	call(400, "/api/listen", object{"server": "other", "id": "e1", "at": 1, "rate": 1})
	call(400, "/api/listen", object{"server": server, "id": "e1", "at": 1, "rate": 99})
	key := say(nil).Key
	for _, path := range []string{"/", "/index.html", "/api/home", "/api/listen", "/api/item?server=" + server + "&id=e1", "/listen/wrong/ear1/where", "/play/x/y"} {
		if code, body := ask("GET", path, ""); code != 404 {
			t.Errorf("%s: %d %.80s", path, code, body)
		}
	}
	if code, body := ask("GET", "/listen/"+key, ""); code != 200 || !strings.Contains(body, "listen.js") {
		t.Fatal(code, body)
	}
	if code, _ := ask("POST", "/listen/"+key+"/ear1/sound", `{}`); code == 200 {
		t.Error("sound for a phone that isn't there")
	}
	res, err := http.Get(web.URL + "/listen/" + key + "/ear1/where")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	next := func() string { lines.Scan(); return lines.Text() }
	if first := next(); !strings.Contains(first, `"at":40`) || !strings.Contains(first, `"title":"Show`) || strings.Contains(first, server) || strings.Contains(first, "http") {
		t.Errorf("a phone hears %s", first)
	}
	code, body := ask("POST", "/listen/"+key+"/ear1/sound", `{"audio":"99"}`)
	var sound struct {
		URL string
		HLS bool
	}
	if json.Unmarshal([]byte(body), &sound); code != 200 || !sound.HLS {
		t.Fatal(code, body)
	}
	if code, body := ask("GET", sound.URL, ""); code != 200 || !strings.Contains(body, "#EXTINF") {
		t.Error(code, body)
	}
	if got := say(object{"key": key, "at": 50, "paused": true}); got.People != 1 || got.Key != key {
		t.Errorf("%+v", got)
	}
	if line := next(); !strings.Contains(line, `"at":50`) || !strings.Contains(line, `"paused":true`) {
		t.Error(line)
	}
	if say(object{"key": key, "id": "e2"}); !strings.Contains(next(), `"step":2`) {
		t.Error("the next film wasn't told")
	}
	if got := say(object{"key": "someone-elses"}); !got.Over {
		t.Errorf("%+v", got)
	}
	say(object{"key": key, "over": true})
	if line := next(); !strings.Contains(line, `"over":true`) {
		t.Error(line)
	}
	for _, path := range []string{"/listen/" + key + "/ear1/where", sound.URL} {
		if code, _ := ask("GET", path, ""); code != 404 {
			t.Errorf("%s still answers %d afterwards", path, code)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if s := told(); s != "" {
		t.Errorf("the media server was told %s", s)
	}
}
