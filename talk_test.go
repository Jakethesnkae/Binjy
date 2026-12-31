package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTalk(t *testing.T) {
	h := &Room{members: []*member{{id: "a", name: "Ann", host: true}, {id: "b", name: "Ben"}}}
	ann, ben := h.members[0], h.members[1]
	now := func() string {
		raw, _ := json.Marshal(object{"talk": h.talkFor(ben), "wishes": h.wishesFor(ben)})
		return string(raw)
	}
	do := func(m *member, bad bool, d roomCall) {
		t.Helper()
		if err := h.party(m, d, time.Now()); (err != nil) != bad {
			t.Errorf("%+v: %v", d, err)
		}
	}
	do(ann, false, roomCall{Do: "say", Text: "  Hello\n\u202Eall <b> "})
	do(ben, false, roomCall{Do: "react", Text: "😂"})
	do(ben, true, roomCall{Do: "react", Text: "anything"})
	do(ben, true, roomCall{Do: "say", Text: " \n "})
	if got := now(); !strings.Contains(got, `"text":"Hello all \u003cb\u003e"`) || !strings.Contains(got, "😂") || strings.Count(got, `"mine":true`) != 1 {
		t.Error(got)
	}
	do(ben, false, roomCall{Do: "wish", Title: "Paper Moons", Sub: "2022", Kind: "movie", IDs: []string{"tmdb:5", "javascript:x"}})
	do(ann, false, roomCall{Do: "wish", Title: "Paper Moons", Sub: "2022", Kind: "movie"}) // the same is a vote
	do(ann, true, roomCall{Do: "wish", Title: "x", Kind: "song"})
	if got := now(); !strings.Contains(got, `"votes":2`) || !strings.Contains(got, `"ids":["tmdb:5"]`) {
		t.Error(got)
	}
	n := h.wishes[0].n
	do(ben, false, roomCall{Do: "vote", N: n})
	if got := now(); !strings.Contains(got, `"votes":1`) || !strings.Contains(got, `"mine":false,"n":`) {
		t.Error(got)
	}
	do(ann, false, roomCall{Do: "wish", Title: "Other", Kind: "show"})
	do(ben, true, roomCall{Do: "unwish", N: h.wishes[1].n}) // someone else's
	do(ann, false, roomCall{Do: "unwish", N: n})            // the host may
	if len(h.wishes) != 1 {
		t.Error(now())
	}
	for range 20 {
		h.party(ben, roomCall{Do: "say", Text: "x"}, time.Now())
	}
	if len(ben.spoke) != 10 {
		t.Error("nobody may flood a room", len(ben.spoke))
	}
}
