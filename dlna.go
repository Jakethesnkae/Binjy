package main

// TVs that take films over DLNA, as most from Samsung, LG and Sony do. They get orders as small XML letters.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	dlnaKind     = "urn:schemas-upnp-org:device:MediaRenderer:1"
	dlnaQuestion = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + dlnaKind + "\r\n\r\n"
	dlnaPlay     = "urn:schemas-upnp-org:service:AVTransport:1"
	dlnaSound    = "urn:schemas-upnp-org:service:RenderingControl:1"
	dlnaAbout    = "urn:schemas-upnp-org:service:ConnectionManager:1"
)

// dlnaPlace is where an answer says the TV describes itself. That has to be on the TV itself.
func dlnaPlace(said string, from net.IP) string {
	for _, line := range strings.Split(said, "\n") {
		k, v, _ := strings.Cut(line, ":")
		if v = strings.TrimSpace(v); strings.EqualFold(k, "location") {
			if at, err := url.Parse(v); err == nil && at.Scheme == "http" && at.Hostname() == from.String() {
				return v
			}
		}
	}
	return ""
}

type dlnaDevice struct {
	DeviceType   string `xml:"deviceType"`
	FriendlyName string `xml:"friendlyName"`
	ModelName    string `xml:"modelName"`
	UDN          string
	Services     []struct {
		ServiceType string `xml:"serviceType"`
		ControlURL  string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []dlnaDevice `xml:"deviceList>device"`
}

var dlnaClient = &http.Client{Timeout: 8 * time.Second, Transport: transport(&net.Dialer{Timeout: 4 * time.Second}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func dlnaTV(ctx context.Context, where string) (t tv, ok bool) {
	res, err := send(ctx, dlnaClient, "GET", where, http.Header{"Accept": {"*/*"}}, nil)
	if err != nil {
		return t, false
	}
	defer res.Body.Close()
	var root struct {
		Base   string     `xml:"URLBase"`
		Device dlnaDevice `xml:"device"`
	}
	if xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&root) != nil {
		return t, false
	}
	base, err := url.Parse(where)
	if err != nil {
		return t, false
	}
	place := func(at string) string { // never somewhere else than on the TV
		to, err := base.Parse(at)
		if err != nil || at == "" || to.Host != base.Host || to.Scheme != "http" {
			return ""
		}
		return to.String()
	}
	about := ""
	var read func(d dlnaDevice)
	read = func(d dlnaDevice) {
		if strings.HasPrefix(d.DeviceType, strings.TrimSuffix(dlnaKind, "1")) && t.ID == "" {
			t = tv{ID: strings.TrimPrefix(d.UDN, "uuid:"), Name: short(strings.TrimSpace(d.FriendlyName), 60), Kind: "dlna", Model: short(d.ModelName, 60)}
			for _, s := range d.Services {
				switch s.ServiceType {
				case dlnaPlay:
					t.transport = place(s.ControlURL)
				case dlnaSound:
					t.volume = place(s.ControlURL)
				case dlnaAbout:
					about = place(s.ControlURL)
				}
			}
		}
		for _, inner := range d.Devices {
			read(inner)
		}
	}
	read(root.Device)
	if !validID.MatchString(t.ID) || t.Name == "" || t.transport == "" {
		return t, false
	}
	if about != "" {
		if said, err := dlnaTell(ctx, about, dlnaAbout, "GetProtocolInfo", nil); err == nil {
			t.takes = strings.ToLower(said["Sink"])
		}
	}
	// A speaker, or an app on a computer that only plays music, says so.
	return t, t.takes == "" || strings.Contains(t.takes, "video/") || strings.Contains(t.takes, "*:*:*")
}

func escapeXML(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// dlnaTell gives an order and reads what comes back, by name.
func dlnaTell(ctx context.Context, where, service, what string, more [][2]string) (map[string]string, error) {
	body := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` + what + ` xmlns:u="` + service + `">`
	for _, m := range more {
		body += "<" + m[0] + ">" + escapeXML(m[1]) + "</" + m[0] + ">"
	}
	body += "</u:" + what + "></s:Body></s:Envelope>"
	r, err := http.NewRequestWithContext(ctx, "POST", where, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	r.Header["SOAPAction"] = []string{`"` + service + "#" + what + `"`} // some TVs only know it written like this
	res, err := dlnaClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		return nil, statusError(res.StatusCode)
	}
	said, name := map[string]string{}, ""
	for d := xml.NewDecoder(io.LimitReader(res.Body, 1<<20)); ; {
		t, err := d.Token()
		if err == io.EOF {
			return said, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			name = t.Name.Local
		case xml.EndElement:
			name = ""
		case xml.CharData:
			if name != "" {
				said[name] += string(t)
			}
		}
	}
}

type dlna struct {
	tv    tv
	began time.Time
	moved bool // it really played
	last  float64
	long  float64
	loud  float64
	asked time.Time // when it was last asked how loud it is
}

func newDLNA(ctx context.Context, t tv) (*dlna, error) {
	_, err := dlnaTell(ctx, t.transport, dlnaPlay, "GetTransportInfo", [][2]string{{"InstanceID", "0"}})
	return &dlna{tv: t, loud: -1}, err
}

func (d *dlna) order(ctx context.Context, what string, more ...[2]string) (map[string]string, error) {
	return dlnaTell(ctx, d.tv.transport, dlnaPlay, what, append([][2]string{{"InstanceID", "0"}}, more...))
}

func dlnaClock(s float64) string {
	n := int(s)
	return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
}

func dlnaSeconds(s string) float64 {
	out := 0.
	for _, part := range strings.Split(strings.TrimSpace(s), ":") {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0
		}
		out = out*60 + n
	}
	return out
}

func (d *dlna) load(ctx context.Context, m media) error {
	d.order(ctx, "Stop") // some only take a new film while nothing plays
	flags := "DLNA.ORG_OP=01;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	if m.kind == "video/mp2t" {
		flags = "DLNA.ORG_OP=00;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	}
	about := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="1" parentID="0" restricted="1"><dc:title>` + escapeXML(cmp.Or(m.title, "Film")) +
		`</dc:title><upnp:class>object.item.videoItem.movie</upnp:class><res protocolInfo="http-get:*:` + m.kind + `:` + flags + `" duration="` + dlnaClock(m.length) + `">` + escapeXML(m.url) + `</res></item></DIDL-Lite>`
	if _, err := d.order(ctx, "SetAVTransportURI", [2]string{"CurrentURI", m.url}, [2]string{"CurrentURIMetaData", about}); err != nil {
		return err
	}
	d.began, d.moved, d.last, d.long = time.Now(), false, 0, m.length
	if _, err := d.order(ctx, "Play", [2]string{"Speed", "1"}); err != nil {
		return err
	}
	if m.start > 1 { // only once it plays does it know where that is
		for range 40 {
			said, err := d.order(ctx, "GetTransportInfo")
			if err == nil && said["CurrentTransportState"] == "PLAYING" {
				break
			}
			if err == nil && time.Since(d.began) > 5*time.Second && strings.HasPrefix(said["CurrentTransportState"], "STOPPED") {
				return userError(d.tv.Name + " couldn't play this")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		d.do(ctx, "seek", m.start) // one that can't starts at the beginning
	}
	return nil
}

func (d *dlna) state(ctx context.Context) (s tvState, err error) {
	how, err := d.order(ctx, "GetTransportInfo")
	if err != nil {
		return s, err
	}
	where, err := d.order(ctx, "GetPositionInfo")
	if err != nil {
		return s, err
	}
	if d.tv.volume != "" && (d.loud < 0 || time.Since(d.asked) > 5*time.Second) {
		d.asked = time.Now()
		if said, err := dlnaTell(ctx, d.tv.volume, dlnaSound, "GetVolume", [][2]string{{"InstanceID", "0"}, {"Channel", "Master"}}); err == nil {
			n, _ := strconv.ParseFloat(said["CurrentVolume"], 64)
			d.loud = math.Max(0, math.Min(1, n/100))
		}
	}
	s.volume = math.Max(0, d.loud)
	s.at, s.length = dlnaSeconds(where["RelTime"]), dlnaSeconds(where["TrackDuration"])
	switch how["CurrentTransportState"] {
	case "PLAYING":
		if s.at > 0 {
			d.moved, d.last = true, s.at
		}
	case "PAUSED_PLAYBACK", "PAUSED_RECORDING":
		s.paused = true
	case "TRANSITIONING":
		s.loading = true
		s.at = math.Max(s.at, d.last)
	default:
		switch long := cmp.Or(s.length, d.long); {
		case d.moved && long > 0 && d.last > long-15:
			s.over = true
		case d.moved:
			s.left = true
		case time.Since(d.began) > 12*time.Second:
			s.failed = true // it never got going
		default:
			s.loading = true
		}
	}
	return s, nil
}

func (d *dlna) do(ctx context.Context, what string, to float64) (err error) {
	switch what {
	case "play":
		_, err = d.order(ctx, "Play", [2]string{"Speed", "1"})
	case "pause":
		_, err = d.order(ctx, "Pause")
	case "stop":
		_, err = d.order(ctx, "Stop")
	case "seek":
		d.last = to
		_, err = d.order(ctx, "Seek", [2]string{"Unit", "REL_TIME"}, [2]string{"Target", dlnaClock(to)})
	case "volume":
		if d.tv.volume == "" {
			return nil
		}
		d.loud = to
		_, err = dlnaTell(ctx, d.tv.volume, dlnaSound, "SetVolume", [][2]string{{"InstanceID", "0"}, {"Channel", "Master"}, {"DesiredVolume", strconv.Itoa(int(math.Round(to * 100)))}})
	}
	return err
}

func (d *dlna) close() {}
