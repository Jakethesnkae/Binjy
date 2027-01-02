package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

type webFile struct {
	plain, packed []byte
	tag           string
}

// website serves the pages. A file is compressed the first time it's asked for, and has a fingerprint, so a browser that already has it isn't sent it again.
func website(files fs.FS) http.Handler {
	all := map[string]func() webFile{}
	fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			all[name] = sync.OnceValue(func() webFile {
				plain, _ := fs.ReadFile(files, name) // it's part of the program, so it can always be read
				if name == "index.html" {            // so a browser asks for this one page, and not again for each of its files
					plain = itsFiles.ReplaceAllFunc(plain, func(b []byte) []byte {
						if load, ok := all[string(itsFiles.FindSubmatch(b)[1])]; ok {
							return fmt.Appendf(nil, "%s?v=%s", b, load().tag)
						}
						return b
					})
				}
				return pack(plain, name)
			})
		}
		return err
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		load, ok := all[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		f := load()
		if r.URL.Query().Get("v") == f.tag { // its address changes along with it
			w.Header().Set("Cache-Control", "max-age=31536000, immutable")
		}
		body := f.plain
		w.Header().Set("ETag", `"`+f.tag+`"`)
		if f.packed != nil {
			w.Header().Set("Vary", "Accept-Encoding")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("ETag", `"`+f.tag+`-gz"`)
				body = f.packed
			}
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	})
}

var itsFiles = regexp.MustCompile(`(?:src|href)="/([\w./-]+)`)

func pack(plain []byte, name string) webFile {
	f := webFile{plain: plain, tag: fmt.Sprintf("%x", sha256.Sum256(plain))[:16]}
	if !packs { // inside an app it only takes time
		return f
	}
	switch path.Ext(name) {
	case ".html", ".css", ".js", ".svg", ".wasm", ".txt":
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		w.Write(plain)
		w.Close()
		f.packed = out.Bytes()
	}
	return f
}
