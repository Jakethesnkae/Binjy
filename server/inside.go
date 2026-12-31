package main

// Mizly as a part of an app, for an iPhone, where an app can't start another program. ios.go lets Swift call this.

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var inside struct {
	sync.Mutex
	app *App
	on  net.Listener
}

// openInside gives the address that lets the app's page in. It's called again each time the app comes back, because iOS can take the port away while an app sleeps.
func openInside(folder string) (string, error) {
	inside.Lock()
	defer inside.Unlock()
	if inside.app == nil {
		os.Setenv("DATA_DIR", folder)
		app := &App{hub: newHub(), pins: map[string]*plexPin{}}
		if err := app.openHere(context.Background(), folder, ""); err != nil {
			return "", err
		}
		go app.hub.remember(context.Background(), filepath.Join(folder, "busy.json"))
		inside.app = app
	}
	if inside.on != nil {
		if res, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get("http://" + inside.on.Addr().String() + "/healthz"); err == nil {
			res.Body.Close()
		} else {
			inside.on.Close()
			inside.on = nil
		}
	}
	if inside.on == nil {
		on, err := listenLocal(inside.app.local.key)
		if err != nil {
			return "", err
		}
		inside.on = on
		go (&http.Server{Handler: inside.app.routes(), ReadHeaderTimeout: 10 * time.Second}).Serve(on)
	}
	return "http://" + inside.on.Addr().String() + "/open/" + inside.app.local.key, nil
}
