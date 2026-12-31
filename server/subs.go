package main

// Text subtitles for the browser to draw. Letting the media server burn them into the picture would make it
// convert the whole video, so they are read out of the file here, with the fonts that came with them.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxFonts    = 40
	maxFontSize = 40 << 20
	maxSubtitle = 32 << 20
	maxUnpacked = 200 << 20 // all fonts of one film
	maxReading  = 8         // tracks kept for one media server
	maxKept     = 60        // and for all of them
)

var canExtract = func() bool {
	_, err := exec.LookPath("ffmpeg")
	if err != nil {
		log.Print("ffmpeg isn't installed, so the media servers have to burn subtitles in, which is slower to start")
	}
	return err == nil
}()

// subJob reads one track. Everyone in a room shares it, and it hands out lines while it is still reading.
type subJob struct {
	mu      sync.Mutex
	more    *sync.Cond
	text    []byte
	done    bool
	err     error
	readers int
	used    time.Time
	stop    context.CancelFunc
	dir     string // the file's own fonts, numbered
}

func (j *subJob) idle(d time.Duration) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.readers == 0 && time.Since(j.used) > d
}

func (j *subJob) remove() {
	j.stop()
	os.RemoveAll(j.dir)
}

// Write takes ffmpeg's output.
func (j *subJob) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.text)+len(p) > maxSubtitle {
		return 0, errors.New("subtitles too long")
	}
	j.text = append(j.text, p...)
	j.more.Broadcast()
	return len(p), nil
}

func (j *subJob) run(ctx context.Context, c *Connection, h http.Header, s *Subtitles) error {
	h.Set("Accept", "*/*")
	res, err := send(ctx, c.client(), "GET", s.URL, h, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return statusError(res.StatusCode)
	}
	if !canExtract && s.Stream < 0 {
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxSubtitle))
		if err != nil {
			return err
		}
		if !s.Styled {
			raw = toASS(raw)
		}
		_, err = j.Write(raw)
		return err
	}
	args := []string{"-v", "error", "-nostdin", "-protocol_whitelist", "pipe"} // the file can't make ffmpeg open anything else
	pick, codec := "0:s:0", "ass"
	if s.Stream >= 0 {
		pick = "0:" + strconv.Itoa(s.Stream)
		for n := range maxFonts { // numbered, because the names inside the file can't be trusted as paths
			args = append(args, "-dump_attachment:t:"+strconv.Itoa(n), filepath.Join(j.dir, strconv.Itoa(n)))
		}
	}
	if s.Styled {
		codec = "copy"
	}
	args = append(args, "-i", "pipe:0", "-map", pick, "-c:s", codec, "-f", "ass", "-ignore_readorder", "1", "-flush_packets", "1", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var said bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = res.Body, j, &said, 2*time.Second
	done := make(chan struct{})
	defer close(done)
	go j.watch(done)
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("%w: %.200s", err, said.String())
	}
	return ctx.Err()
}

// watch stops the reading when a film unpacks more than any real one has, before that fills the disk.
func (j *subJob) watch(done chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-time.After(100 * time.Millisecond):
		}
		all := int64(0)
		files, _ := os.ReadDir(j.dir)
		for _, f := range files {
			if about, err := f.Info(); err == nil {
				all += about.Size()
			}
		}
		if all > maxUnpacked {
			j.stop()
			os.RemoveAll(j.dir)
			return
		}
	}
}

// makeRoom drops what nobody reads any more, the oldest first, until there is place for one more. Call with the hub locked.
func (h *Hub) makeRoom(server string) error {
	for {
		mine, oldest, since := 0, "", time.Now()
		for key := range h.subs {
			if strings.HasPrefix(key, server) {
				mine++
			}
		}
		if mine < maxReading && len(h.subs) < maxKept {
			return nil
		}
		for key, j := range h.subs {
			if mine >= maxReading && !strings.HasPrefix(key, server) {
				continue
			}
			j.mu.Lock()
			if j.readers == 0 && !j.used.After(since) {
				oldest, since = key, j.used
			}
			j.mu.Unlock()
		}
		if oldest == "" {
			return userError("Too many subtitles are being read right now. Try again in a moment")
		}
		h.subs[oldest].remove()
		delete(h.subs, oldest)
	}
}

// subtitleJob joins the reading that is under way for this track, or starts it.
func (h *Hub) subtitleJob(p *Play) (*subJob, error) {
	c := p.on.Conn()
	key := c.ID + " " + strconv.Itoa(p.Subs.Stream) + " " + p.Subs.URL
	h.mu.Lock()
	defer h.mu.Unlock()
	if j := h.subs[key]; j != nil {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.err == nil {
			j.readers++
			return j, nil
		}
		j.remove()
		delete(h.subs, key)
	}
	if err := h.makeRoom(c.ID + " "); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "mizly-fonts-")
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithTimeout(context.Background(), time.Hour)
	j := &subJob{readers: 1, stop: stop, dir: dir, used: time.Now()}
	j.more = sync.NewCond(&j.mu)
	h.subs[key] = j
	go func() {
		err := j.run(ctx, c, p.on.Headers(p.Device), p.Subs)
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("%s: subtitles: %v", c.Name, err)
		}
		j.mu.Lock()
		j.done, j.err = true, err
		j.more.Broadcast()
		j.mu.Unlock()
	}()
	return j, nil
}

// leave stops a half-read file once nobody is waiting for it.
func (j *subJob) leave() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.readers--
	j.used = time.Now()
	if j.readers == 0 && !j.done {
		j.err = context.Canceled
		j.stop()
	}
}

// next waits for more than have bytes, the end, or the viewer leaving.
func (j *subJob) next(ctx context.Context, have int) (more []byte, done bool, err error) {
	defer context.AfterFunc(ctx, func() { j.mu.Lock(); j.more.Broadcast(); j.mu.Unlock() })()
	j.mu.Lock()
	defer j.mu.Unlock()
	for len(j.text) <= have && !j.done && ctx.Err() == nil {
		j.more.Wait()
	}
	return j.text[have:], j.done, errors.Join(j.err, ctx.Err())
}

func (a *App) subtitlePlay(r *http.Request) (*Play, error) {
	p, err := a.hub.play(r.PathValue("key"))
	if err == nil && p.Subs == nil {
		err = errGone
	}
	return p, err
}

// subtitles sends the track as it is read, so the first lines are there long before the whole file has been.
func (a *App) subtitles(w http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.subtitlePlay(r)
	if err != nil {
		return nil, err
	}
	j, err := a.hub.subtitleJob(p)
	if err != nil {
		return nil, err
	}
	defer j.leave()
	for sent := 0; ; {
		text, done, err := j.next(r.Context(), sent)
		if err != nil && sent == 0 {
			return nil, userError("The subtitles couldn't be read")
		}
		if sent == 0 {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
		}
		if _, bad := w.Write(text); bad != nil || err != nil {
			panic(http.ErrAbortHandler) // half a file must not look like a whole one
		}
		sent += len(text)
		if done {
			return nil, nil
		}
		http.NewResponseController(w).Flush()
	}
}

func isFont(start []byte) bool {
	for _, magic := range []string{"\x00\x01\x00\x00", "OTTO", "ttcf", "true", "wOFF", "wOF2"} {
		if bytes.HasPrefix(start, []byte(magic)) {
			return true
		}
	}
	return false
}

// fonts lists the numbers to ask for. Those inside a video file sit before its first subtitle line.
func (a *App) fonts(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.subtitlePlay(r)
	if err != nil {
		return nil, err
	}
	found := []int{}
	if p.Subs.Stream < 0 {
		for n := range min(len(p.Subs.Fonts), maxFonts) {
			found = append(found, n)
		}
		return found, nil
	}
	j, err := a.hub.subtitleJob(p)
	if err != nil {
		return nil, err
	}
	defer j.leave()
	if _, _, err := j.next(r.Context(), 0); err != nil {
		return nil, userError("The subtitles couldn't be read")
	}
	for n := range maxFonts {
		if f, err := os.Open(filepath.Join(j.dir, strconv.Itoa(n))); err == nil {
			start := make([]byte, 4)
			io.ReadFull(f, start)
			if f.Close(); isFont(start) {
				found = append(found, n)
			}
		}
	}
	return found, nil
}

func (a *App) font(w http.ResponseWriter, r *http.Request) (any, error) {
	p, err := a.subtitlePlay(r)
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 || n >= maxFonts {
		return nil, errGone
	}
	var from io.ReadCloser
	if p.Subs.Stream < 0 {
		if n >= len(p.Subs.Fonts) {
			return nil, errGone
		}
		h := p.on.Headers(p.Device)
		h.Set("Accept", "*/*")
		res, err := send(r.Context(), p.on.Conn().client(), "GET", p.Subs.Fonts[n], h, nil)
		if err != nil {
			return nil, err
		}
		if from = res.Body; res.StatusCode != 200 {
			from.Close()
			return nil, errGone
		}
	} else {
		j, err := a.hub.subtitleJob(p)
		if err != nil {
			return nil, err
		}
		defer j.leave()
		if from, err = os.Open(filepath.Join(j.dir, strconv.Itoa(n))); err != nil {
			return nil, errGone
		}
	}
	defer from.Close()
	data, err := io.ReadAll(io.LimitReader(from, maxFontSize))
	if err != nil || !isFont(data) {
		return nil, errGone
	}
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
	return nil, nil
}
