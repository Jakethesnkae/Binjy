package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"path"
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
			all[name] = sync.OnceValue(func() webFile { return pack(files, name) })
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

func pack(files fs.FS, name string) webFile {
	plain, _ := fs.ReadFile(files, name) // it's part of the program, so it can always be read
	f := webFile{plain: plain, tag: fmt.Sprintf("%x", sha256.Sum256(plain))[:16]}
	switch path.Ext(name) {
	case ".html", ".css", ".js", ".svg", ".wasm":
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		w.Write(plain)
		w.Close()
		f.packed = out.Bytes()
	}
	return f
}
