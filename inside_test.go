package main

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
)

func TestInside(t *testing.T) {
	t.Setenv("MIZLY_PAGES", "http://127.0.0.1:1/pages.bin")
	t.Setenv("DATA_DIR", "")
	folder := t.TempDir()
	at, err := openInside(folder)
	if err != nil {
		t.Fatal(err)
	}
	works := func() {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		page := &http.Client{Jar: jar}
		if res, err := page.Get(at); err != nil || res.StatusCode != 200 {
			t.Fatal(res, err)
		}
		home := at[:len(at)-len("/open/"+inside.app.local.key)] + "/api/home"
		if res, err := page.Get(home); err != nil || res.StatusCode != 200 {
			t.Fatal(res, err)
		}
		if res, err := http.Get(home); err != nil || res.StatusCode != 401 {
			t.Fatal("anyone can look in: ", res, err)
		}
	}
	works()
	if again, err := openInside(folder); err != nil || again != at {
		t.Fatal(again, err)
	}
	inside.on.Close() // what iOS does while the app sleeps
	if again, err := openInside(folder); err != nil || again != at {
		t.Fatal(again, err)
	}
	works()
}
