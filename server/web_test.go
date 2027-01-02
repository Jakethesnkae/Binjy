package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebsite(t *testing.T) {
	packs = true
	defer func() { packs = false }()
	script := strings.Repeat("play() ", 500)
	site := website(fstest.MapFS{"index.html": {Data: []byte(`<p>hi<script src="/ui.js"></script><a href="/gone">`)}, "ui.js": {Data: []byte(script)}, "font.woff2": {Data: []byte("wOF2")}})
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
	home := get("/", "", "")
	page := text(home.Body)
	if at := regexp.MustCompile(`^<p>hi<script src="(/ui\.js\?v=\w+)"></script><a href="/gone">$`).FindStringSubmatch(page); at == nil {
		t.Errorf("the page must name the version of each file: %s", page)
	} else if kept := get(at[1], "", "").Header.Get("Cache-Control"); !strings.Contains(kept, "immutable") {
		t.Errorf("a file by its version is kept with %q", kept)
	}
	if old := get("/ui.js?v=0", "", "").Header.Get("Cache-Control"); old != "" {
		t.Errorf("an old version is kept with %q", old)
	}
	if !strings.HasPrefix(home.Header.Get("Content-Type"), "text/html") {
		t.Error("/ must be the page")
	}
	if none := get("/../main.go", "", ""); none.StatusCode != 404 {
		t.Errorf("a file that isn't there got %d", none.StatusCode)
	}
}

// Every text is there in every language, with the same numbers and names in it.
func TestLanguages(t *testing.T) {
	raw, err := os.ReadFile("web/lang.txt")
	if err != nil {
		t.Fatal(err)
	}
	holes, columns, seen := regexp.MustCompile(`\{\d?\}`), 0, map[string]bool{}
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words := strings.Split(line, "|")
		if columns == 0 {
			columns = len(words)
		}
		if len(words) != columns || seen[words[0]] {
			t.Errorf("%d languages instead of %d, or twice: %q", len(words), columns, words[0])
		}
		seen[words[0]] = true
		for n, w := range words {
			if strings.TrimSpace(w) == "" || len(holes.FindAllString(w, -1)) != strings.Count(words[0], "{}") {
				t.Errorf("language %d of %q: %q", n+1, words[0], w)
			}
		}
	}
	if columns < 10 || len(seen) < 600 {
		t.Error(columns, len(seen))
	}
}
