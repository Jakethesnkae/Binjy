package main

// Talking in a room, and voting on what to watch. Nothing of it is written down: it goes with the room.

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

type said struct {
	n                 int
	member, who, text string
	react             bool // one of the faces, which only floats by
	at                time.Time
}

type wish struct {
	n                int
	title, sub, kind string
	ids              []string
	by, who          string
	votes            map[string]bool
}

const (
	mostTalk   = 60
	mostWishes = 12
)

// publicIDs is how a public film database calls a title.
var publicIDs = regexp.MustCompile(`^(tmdb|imdb|tvdb):\w{1,20}$`)

var faces = []string{"😂", "😮", "❤️", "👏", "😱", "😢"}

// clean takes out what could break a line or turn it around.
func clean(s string, most int) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		if unicode.Is(unicode.Bidi_Control, c) {
			return -1
		}
		return c
	}, s)
	return short(strings.Join(strings.Fields(s), " "), most)
}

// party does what has nothing to do with the film. Call with the hub locked.
func (r *Room) party(m *member, d roomCall, now time.Time) error {
	if d.Do == "say" || d.Do == "react" || d.Do == "wish" {
		m.spoke = slices.DeleteFunc(m.spoke, func(t time.Time) bool { return now.Sub(t) > 5*time.Second })
		if len(m.spoke) >= 10 {
			return userError("That's a lot at once. Wait a moment")
		}
		m.spoke = append(m.spoke, now)
	}
	at := slices.IndexFunc(r.wishes, func(w *wish) bool { return w.n == d.N })
	switch d.Do {
	case "say", "react":
		text := clean(d.Text, 300)
		if text == "" || d.Do == "react" && !slices.Contains(faces, d.Text) {
			return userError("Bad request")
		}
		r.count++
		r.talk = append(r.talk, said{r.count, m.id, m.name, text, d.Do == "react", now})
		r.talk = r.talk[max(0, len(r.talk)-mostTalk):]
	case "wish":
		w := &wish{title: clean(d.Title, 150), sub: clean(d.Sub, 40), kind: d.Kind, by: m.id, who: m.name, votes: map[string]bool{m.id: true}}
		for _, id := range d.IDs[:min(len(d.IDs), 6)] {
			if publicIDs.MatchString(id) {
				w.ids = append(w.ids, id)
			}
		}
		if w.title == "" || w.kind != "movie" && w.kind != "show" && w.kind != "episode" {
			return userError("Bad request")
		}
		if had := slices.IndexFunc(r.wishes, func(o *wish) bool { return o.kind == w.kind && o.title == w.title && o.sub == w.sub }); had >= 0 {
			r.wishes[had].votes[m.id] = true
			return nil
		}
		if len(r.wishes) >= mostWishes {
			return userError("That's enough to choose from. Vote for one of these")
		}
		r.count++
		w.n = r.count
		r.wishes = append(r.wishes, w)
	case "vote":
		if at < 0 {
			return errGone
		}
		if d.On {
			r.wishes[at].votes[m.id] = true
		} else {
			delete(r.wishes[at].votes, m.id)
		}
	case "unwish":
		if at < 0 {
			return errGone
		}
		if !m.host && r.wishes[at].by != m.id {
			return userError("Only the host can do that")
		}
		r.wishes = slices.Delete(r.wishes, at, at+1)
	default:
		return userError("Bad request")
	}
	return nil
}

func (r *Room) talkFor(me *member) []object {
	out := []object{}
	for _, s := range r.talk {
		if s.react && time.Since(s.at) > 10*time.Second {
			continue
		}
		out = append(out, object{"n": s.n, "who": s.who, "text": s.text, "react": s.react, "mine": s.member == me.id, "at": s.at.UnixMilli()})
	}
	return out
}

func (r *Room) wishesFor(me *member) []object {
	out := []object{}
	for _, w := range r.wishes {
		votes := 0
		for id := range w.votes { // those who left don't count
			if r.member(id) != nil {
				votes++
			}
		}
		out = append(out, object{"n": w.n, "title": w.title, "sub": w.sub, "kind": w.kind, "ids": w.ids, "who": w.who, "votes": votes, "mine": w.votes[me.id], "own": w.by == me.id})
	}
	return out
}
