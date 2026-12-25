package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebsite(t *testing.T) {
	script := strings.Repeat("play() ", 500)
	site := website(fstest.MapFS{"index.html": {Data: []byte("<p>hi")}, "ui.js": {Data: []byte(script)}, "font.woff2": {Data: []byte("wOF2")}})
	get := func(path, encoding, have string) *http.Response {
		r, w := httptest.NewRequest("GET", path, nil), httptest.NewRecorder()
		r.Header.Set("Accept-Encoding", encoding)
		r.Header.Set("If-None-Match", have)
		site.ServeHTTP(w, r)
		return w.Result()
	}
	text := func(r io.Reader) string { b, _ := io.ReadAll(r); return string(b) }

	packed := get("/ui.js", "gzip, br", "")
	if kind := packed.Header.Get("Content-Type"); packed.Header.Get("Content-Encoding") != "gzip" || !strings.HasPrefix(kind, "text/javascript") {
		t.Fatalf("not compressed, or the wrong type: %v", packed.Header)
	}
	if z, err := gzip.NewReader(packed.Body); err != nil || text(z) != script {
		t.Error("the compressed script must be the same script")
	}
	if again := get("/ui.js", "gzip", packed.Header.Get("ETag")); again.StatusCode != 304 {
		t.Errorf("a browser that has the file got %d", again.StatusCode)
	}
	if plain := get("/ui.js", "", packed.Header.Get("ETag")); plain.StatusCode != 200 || plain.Header.Get("Content-Encoding") != "" || text(plain.Body) != script {
		t.Error("a browser without gzip must get the plain file")
	}
	if font := get("/font.woff2", "gzip", ""); font.Header.Get("Content-Encoding") != "" || text(font.Body) != "wOF2" {
		t.Error("a font is already compressed")
	}
	if home := get("/", "", ""); text(home.Body) != "<p>hi" || !strings.HasPrefix(home.Header.Get("Content-Type"), "text/html") {
		t.Error("/ must be the page")
	}
	if none := get("/../main.go", "", ""); none.StatusCode != 404 {
		t.Errorf("a file that isn't there got %d", none.StatusCode)
	}
}
