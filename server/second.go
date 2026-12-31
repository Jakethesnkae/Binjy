package main

// A second language above the first: the lines of another track, without their looks, at the top of the picture.

import (
	"bytes"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// textCodecs are the subtitles that are words. Those of discs are pictures.
var textCodecs = []string{"srt", "subrip", "ass", "ssa", "vtt", "webvtt", "mov_text"}

// second is where the words of a track can be read on their own, or nil. Without ffmpeg only the media server can take them out of a film, which Plex doesn't.
func (p *Plex) second(id, track string, m plexItem) *Subtitles {
	if len(m.Media) == 0 || len(m.Media[0].Part) == 0 {
		return nil
	}
	part := m.Media[0].Part[0]
	for _, t := range part.Stream {
		if t.StreamType != 3 || t.ID.String() != track || !slices.Contains(textCodecs, t.Codec) {
			continue
		}
		if t.Key != "" {
			return &Subtitles{URL: p.URL + t.Key, Stream: -1, Styled: t.Codec == "ass" || t.Codec == "ssa"}
		}
		if canExtract {
			return &Subtitles{URL: p.URL + part.Key, Stream: t.Index, Styled: t.Codec == "ass" || t.Codec == "ssa"}
		}
	}
	return nil
}

func (e *EmbyFamily) second(id, track string, source embySource) *Subtitles {
	for _, t := range source.MediaStreams {
		if t.Type == "Subtitle" && strconv.Itoa(t.Index) == track && slices.Contains(textCodecs, t.Codec) {
			return &Subtitles{URL: e.URL + "/Videos/" + id + "/" + source.ID + "/Subtitles/" + track + "/0/Stream.srt", Stream: -1}
		}
	}
	return nil
}

func (a *App) secondSubs(w http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.hub.play(r.PathValue("key"))
	track := r.PathValue("track")
	if err != nil || !validID.MatchString(track) {
		return nil, errGone
	}
	on := p.on
	if kids, ok := on.(*forKids); ok {
		on = kids.Adapter
	}
	var from *Subtitles
	switch on := on.(type) {
	case *onDevice:
		if one, ok := on.d.Beside[track]; ok {
			from = &Subtitles{URL: "http://device/" + on.d.Key + "/" + one.File, Stream: -1, Styled: one.Styled}
		}
	case *Plex:
		m, err := on.metadata(r.Context(), p.item)
		if err != nil {
			return nil, err
		}
		from = on.second(p.item, track, m)
	case *EmbyFamily:
		var page struct{ Items []embyItem }
		if err := on.get(r.Context(), "/Items", map[string][]string{"Ids": {p.item}, "Fields": {"MediaSources,MediaStreams"}}, &page); err != nil {
			return nil, err
		}
		if len(page.Items) > 0 && len(page.Items[0].MediaSources) > 0 {
			from = on.second(p.item, track, page.Items[0].MediaSources[0])
		}
	}
	if from == nil {
		return nil, userError("These can't be shown as a second language")
	}
	j, err := a.hub.subtitleJob(&Play{on: p.on, Device: p.Device, Subs: from})
	if err != nil {
		return nil, err
	}
	defer j.leave()
	for read, sent := 0, false; ; {
		text, done, err := j.next(r.Context(), read)
		if err != nil && !sent {
			return nil, userError("The subtitles couldn't be read")
		}
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if !sent {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write([]byte(strings.Replace(plainStyle, "0,2,10,10,10,1", "0,8,10,10,10,1", 1)))
			sent = true
		}
		whole := bytes.LastIndexByte(text, '\n') + 1 // the rest of a line comes with the next piece
		if done {
			whole = len(text)
		}
		for line := range bytes.Lines(text[:whole]) {
			w.Write(plainLine(line))
		}
		read += whole
		if done {
			return nil, nil
		}
		http.NewResponseController(w).Flush()
	}
}

var looksOf = regexp.MustCompile(`\{[^}]*\}`)

// plainLine takes the looks off one line of an ASS file. Drawings, and everything that isn't a line of text, are left out.
func plainLine(line []byte) []byte {
	rest, ok := strings.CutPrefix(strings.TrimRight(string(line), "\r\n"), "Dialogue:")
	parts := strings.SplitN(rest, ",", 10)
	if !ok || len(parts) < 10 || drawn.MatchString(parts[9]) {
		return nil
	}
	text := strings.TrimSpace(looksOf.ReplaceAllString(parts[9], ""))
	if text == "" {
		return nil
	}
	return []byte("Dialogue: 0," + parts[1] + "," + parts[2] + ",Default,,0,0,0,," + text + "\n")
}

var drawn = regexp.MustCompile(`\{[^}]*\\p[1-9]`)
