package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSigning(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("DATA_DIR", folder)
	w := newWorld(t)
	const path = "/api/signing"
	one, two := strings.Repeat("a", 40), strings.Repeat("b", 40)
	var got *signing
	if w.json("owner", path, nil, &got); got != nil {
		t.Error("there is nothing to sign on other servers")
	}
	w.call("owner", 400, path, object{"project": "Mizly", "commit": one})
	os.Mkdir(filepath.Join(folder, "signing"), 0o700)
	os.WriteFile(signingFile("ask.json"), []byte(`{"at":1,"trouble":"","waiting":[{"project":"Mizly","tag":"next","commit":"`+one+`","see":"x","changes":"y"},{"project":"Mizly-android","tag":"v1","commit":"`+two+`"}]}`), 0o600)
	w.call("member", 403, path, nil)
	w.call("member", 403, path, object{"project": "Mizly", "commit": one})
	if _, err := os.Stat(signingFile("yes")); err == nil {
		t.Fatal("somebody else agreed")
	}
	w.call("owner", 400, path, object{"project": "Mizly", "commit": two}) // one that wasn't shown for it
	w.json("owner", path, object{"project": "Mizly", "commit": one}, &got)
	if !got.Waiting[0].Agreed || got.Waiting[1].Agreed {
		t.Errorf("%+v", got)
	}
	w.json("owner", path, object{"project": "Mizly-android", "commit": two}, &got)
	if yes, _ := os.ReadFile(signingFile("yes")); !strings.Contains(string(yes), "Mizly "+one+"\n") || !strings.Contains(string(yes), "Mizly-android "+two+"\n") {
		t.Errorf("%q", yes)
	}
}
