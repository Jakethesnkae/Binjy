package main

// Reads what a media server converts, one piece after the other. For downloads, and for TVs that only take one long file.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type pieces struct {
	on     Adapter
	play   *Play
	base   *url.URL
	text   string
	parts  []string  // the pieces that are known
	long   []float64 // how many seconds each of them is
	at     int       // how many were given out
	pinged time.Time
}

type closing struct {
	io.ReadCloser
	then func()
}

func (c closing) Close() error { defer c.then(); return c.ReadCloser.Close() }

var streamLine = regexp.MustCompile(`(?m)^#EXT-X-STREAM-INF`)

func openPieces(ctx context.Context, on Adapter, play *Play) (*pieces, error) {
	base, err := url.Parse(on.Conn().URL + play.Entry)
	if err != nil {
		return nil, err
	}
	p := &pieces{on: on, play: play, base: base, pinged: time.Now()}
	if p.text, err = p.list(ctx); err != nil {
		return nil, err
	}
	if streamLine.MatchString(p.text) {
		for _, line := range strings.Split(p.text, "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				if p.base, err = base.Parse(line); err != nil {
					return nil, err
				}
				if p.text, err = p.list(ctx); err != nil {
					return nil, err
				}
				break
			}
		}
	}
	p.read()
	return p, nil
}

func (p *pieces) get(ctx context.Context, at *url.URL, wait time.Duration) (*http.Response, error) {
	c := p.on.Conn()
	if home, err := url.Parse(c.URL); err != nil || at.Host != home.Host || at.Scheme != home.Scheme { // the sign-in goes along
		return nil, userError("The server sent this somewhere else")
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	h := p.on.Headers(p.play.Device)
	h.Set("Accept", "*/*")
	res, err := send(ctx, c.client(), "GET", at.String(), h, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		cancel()
		return nil, statusError(res.StatusCode)
	}
	res.Body = closing{res.Body, cancel}
	return res, nil
}

func (p *pieces) list(ctx context.Context) (string, error) {
	res, err := p.get(ctx, p.base, time.Minute)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(limited(res.Body))
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), err
}

func (p *pieces) read() {
	p.parts, p.long = nil, nil
	long := 0.
	for _, line := range strings.Split(p.text, "\n") {
		if m := uriInLine.FindStringSubmatch(line); m != nil && strings.HasPrefix(line, "#EXT-X-MAP") {
			p.parts, p.long = append(p.parts, m[1]), append(p.long, 0)
		} else if said, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			said, _, _ = strings.Cut(said, ",")
			long, _ = strconv.ParseFloat(said, 64)
		} else if line != "" && !strings.HasPrefix(line, "#") {
			p.parts, p.long = append(p.parts, line), append(p.long, long)
			long = 0
		}
	}
}

// skip leaves out the pieces before a moment, and gives where it really starts.
func (p *pieces) skip(to float64) (from float64) {
	for p.at < len(p.parts)-1 && from+p.long[p.at] <= to {
		from += p.long[p.at]
		p.at++
	}
	return from
}

// next gives the address of the next piece, and waits when the server hasn't made it yet. io.EOF is the end.
func (p *pieces) next(ctx context.Context) (*url.URL, error) {
	if time.Since(p.pinged) > 20*time.Second {
		p.on.Ping(ctx, p.play)
		p.pinged = time.Now()
	}
	for p.at >= len(p.parts) {
		if strings.Contains(p.text, "#EXT-X-ENDLIST") {
			return nil, io.EOF
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
		text, err := p.list(ctx)
		if err != nil {
			return nil, err
		}
		p.text = text
		p.read()
	}
	p.at++
	return p.base.Parse(p.parts[p.at-1])
}
