//go:build js

package main

// Mizly inside a TV app. LG's, Samsung's and Vizio's apps are web pages, and those can't start another program,
// so there this runs as WebAssembly in the page itself. The page's calls to Mizly come here instead of going to a server.

import (
	"bytes"
	"context"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"syscall/js"
)

func init() { inPage = openInPage }

// transport uses the TV's own way to ask servers. A redirect counts as a failure, because the sign-in would go along to wherever it points.
func transport(*net.Dialer) http.RoundTripper { return throughPage{} }

type throughPage struct{}

func (throughPage) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Del("User-Agent") // a page can't choose it
	r.Header.Set("js.fetch:redirect", "error")
	return pageTransport.RoundTrip(r)
}

var pageTransport = &http.Transport{}

// openInPage gives the page a function to ask Mizly: mizlyAsk(method, path, headers, body, head, data, end), which gives one to stop with.
func openInPage() {
	folder := env("DATA_DIR", "/mizly")
	app := &App{hub: newHub(), pins: map[string]*plexPin{}}
	if err := app.openHere(context.Background(), folder, ""); err != nil {
		log.Fatal("Mizly couldn't start: ", err)
	}
	go app.hub.remember(context.Background(), filepath.Join(folder, "busy.json"))
	routes := app.routes()
	js.Global().Set("mizlyAsk", js.FuncOf(func(_ js.Value, in []js.Value) any {
		var body []byte
		if in[3].Truthy() {
			body = make([]byte, in[3].Length())
			js.CopyBytesToGo(body, in[3])
		}
		ctx, stop := context.WithCancel(context.Background())
		r, err := http.NewRequestWithContext(ctx, in[0].String(), "http://127.0.0.1"+in[1].String(), bytes.NewReader(body))
		if err != nil {
			stop()
			in[6].Invoke()
			return nil
		}
		for i := range in[2].Length() {
			r.Header.Set(in[2].Index(i).Index(0).String(), in[2].Index(i).Index(1).String())
		}
		r.Header.Set("Cookie", "mizly="+app.local.key) // nothing but this page can call
		r.RequestURI, r.RemoteAddr = in[1].String(), "127.0.0.1:1"
		w := &toPage{h: http.Header{}, head: in[4], data: in[5]}
		go func() {
			defer stop()
			defer in[6].Invoke()
			routes.ServeHTTP(w, r)
			w.WriteHeader(http.StatusOK)
		}()
		var end js.Func
		end = js.FuncOf(func(js.Value, []js.Value) any { stop(); return nil })
		context.AfterFunc(ctx, func() { end.Release() })
		return end
	}))
	js.Global().Call("mizlyReady")
	select {}
}

// toPage hands an answer to the page as it comes.
type toPage struct {
	h          http.Header
	head, data js.Value
	sent       bool
}

func (w *toPage) Header() http.Header { return w.h }
func (w *toPage) Flush()              {}

func (w *toPage) WriteHeader(status int) {
	if w.sent || status < 200 {
		return
	}
	w.sent = true
	h := js.Global().Get("Array").New()
	for name, values := range w.h {
		for _, v := range values {
			h.Call("push", js.ValueOf([]any{name, v}))
		}
	}
	w.head.Invoke(status, h)
}

func (w *toPage) Write(p []byte) (int, error) {
	if !w.sent {
		if w.h.Get("Content-Type") == "" {
			w.h.Set("Content-Type", http.DetectContentType(p))
		}
		w.WriteHeader(http.StatusOK)
	}
	to := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(to, p)
	w.data.Invoke(to)
	return len(p), nil
}
