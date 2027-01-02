package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// box is a pretend Chromecast. It can't show H.265, although its name says so.
type box struct {
	mu          sync.Mutex
	at          string
	app         bool
	loads       []map[string]any
	state, idle string
	place, long float64
	volume      float64
	asked       []string
	drop        bool
	lines       []net.Conn
}

func newBox(t *testing.T) *box {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	made, _ := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1)}, &x509.Certificate{SerialNumber: big.NewInt(1)}, &key.PublicKey, key)
	on, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{made}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { on.Close() })
	b := &box{at: on.Addr().String(), volume: .4, long: 100}
	go func() {
		for {
			c, err := on.Accept()
			if err != nil {
				return
			}
			b.mu.Lock()
			b.lines = append(b.lines, c)
			b.mu.Unlock()
			go b.serve(c)
		}
	}()
	return b
}

func (b *box) serve(c net.Conn) {
	defer c.Close()
	near := map[string]bool{}
	c.Write(castMessage{"receiver-0", castUs, castPulse, `{"type":"PING"}`}.bytes())
	for {
		m, err := readCast(c)
		if err != nil {
			return
		}
		var d map[string]any
		json.Unmarshal([]byte(m.text), &d)
		kind, _ := d["type"].(string)
		b.mu.Lock()
		b.asked = append(b.asked, kind)
		say := func(what string, status any) {
			raw, _ := json.Marshal(object{"type": what, "requestId": d["requestId"], "status": status})
			c.Write(castMessage{m.to, m.from, m.space, string(raw)}.bytes())
		}
		boxed := func() object {
			apps := []object{}
			if b.app {
				apps = append(apps, object{"appId": castApp, "sessionId": "s1", "transportId": "t1"})
			}
			return object{"applications": apps, "volume": object{"level": b.volume}}
		}
		films := func() []object {
			if b.state == "" {
				return []object{}
			}
			return []object{{"mediaSessionId": 7, "playerState": b.state, "idleReason": b.idle, "currentTime": b.place, "media": object{"duration": b.long}}}
		}
		switch {
		case m.space == castLink && kind == "CONNECT":
			near[m.to] = true
		case !near[m.to]: // it only listens to who connected
		case m.space == castBox && kind == "LAUNCH":
			b.app = d["appId"] == castApp
			say("RECEIVER_STATUS", boxed())
		case m.space == castBox && kind == "STOP":
			b.app, b.state = false, ""
			say("RECEIVER_STATUS", boxed())
		case m.space == castBox && kind == "SET_VOLUME":
			b.volume = d["volume"].(map[string]any)["level"].(float64)
			say("RECEIVER_STATUS", boxed())
		case m.space == castBox:
			say("RECEIVER_STATUS", boxed())
		case kind == "LOAD":
			film := d["media"].(map[string]any)
			film["currentTime"] = d["currentTime"]
			b.loads = append(b.loads, film)
			b.state, b.idle, b.place = "PLAYING", "", d["currentTime"].(float64)
			if film["contentType"] == "video/mp4" {
				b.state, b.idle = "IDLE", "ERROR"
			}
			say("MEDIA_STATUS", films())
		case kind == "SEEK":
			b.place = d["currentTime"].(float64)
			say("MEDIA_STATUS", films())
		case kind == "PAUSE":
			b.state = "PAUSED"
			say("MEDIA_STATUS", films())
		case kind == "PLAY":
			b.state = "PLAYING"
			say("MEDIA_STATUS", films())
		case kind == "GET_STATUS":
			say("MEDIA_STATUS", films())
		}
		b.mu.Unlock()
	}
}

// aloud is what a Chromecast answers to the question for everyone.
func aloud(id, name, model string, ca, port int) []byte {
	service := name + "." + castService
	b := append([]byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 2}, castService...)[:12]
	add := func(name string, kind int, data []byte) {
		b = append(b, dnsName(name)...)
		b = binary.BigEndian.AppendUint16(b, uint16(kind))
		b = append(b, 0, 1, 0, 0, 0, 120)
		b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
		b = append(b, data...)
	}
	add(castService, 12, []byte(dnsName(service)))
	add(service, 33, append([]byte{0, 0, 0, 0, byte(port >> 8), byte(port)}, dnsName("box.local")...))
	var txt []byte
	for _, s := range []string{"id=" + id, "fn=" + name, "md=" + model, fmt.Sprintf("ca=%d", ca)} {
		txt = append(append(txt, byte(len(s))), s...)
	}
	add(service, 16, txt)
	return b
}

func TestHearingTVs(t *testing.T) {
	got := castTVs(aloud("abc123", "Living Room", "Chromecast Ultra", 4101, 8009), net.IPv4(192, 168, 1, 9))
	if len(got) != 1 || got[0].Name != "Living Room" || got[0].at != "192.168.1.9:8009" || got[0].Model != "Chromecast Ultra" {
		t.Errorf("%+v", got)
	}
	if got := castTVs(aloud("abc123", "Kitchen", "Google Home Mini", 2052, 8009), net.IPv4(192, 168, 1, 9)); len(got) > 0 {
		t.Error("a speaker has no picture")
	}
	whole := aloud("abc123", "Living Room", "Chromecast", 5, 8009)
	for i := range whole { // half an answer, or a wrong one
		castTVs(whole[:i], net.IPv4(1, 2, 3, 4))
		broken := append([]byte{}, whole...)
		broken[i] = 0xff
		castTVs(broken, net.IPv4(1, 2, 3, 4))
	}
	castTVs([]byte("\x00\x00\x84\x00\x00\x00\x00\x01\x00\x00\x00\x00\xc0\x0c\x00\x10\x00\x01\x00\x00\x00\x00\x00\x00"), nil) // a name that points at itself
	for said, want := range map[string]string{"HTTP/1.1 200 OK\r\nLOCATION: http://192.168.1.9:80/x.xml\r\n": "http://192.168.1.9:80/x.xml", "HTTP/1.1 200 OK\r\nLocation: http://evil.com/x\r\n": "", "HTTP/1.1 200 OK\r\nLocation: http://192.168.1.1/x\r\n": ""} {
		if got := dlnaPlace(said, net.IPv4(192, 168, 1, 9)); got != want {
			t.Errorf("%q: %q", said, got)
		}
	}
}

// castHome is a media server with a film for castTests, and Mizly in an app next to it.
func castHome(t *testing.T) (call func(int, string, any) string, server string, told func() string, a *App) {
	var mu sync.Mutex
	var said []string
	jelly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/Sessions/Playing") {
			said = append(said, r.URL.Path+string(raw))
		}
		mu.Unlock()
		episode := func(n int) string {
			return fmt.Sprintf(`{"Id":"e%d","Type":"Episode","Name":"Part %d","SeriesName":"Show","SeriesId":"s1","ParentIndexNumber":1,"IndexNumber":%d,"RunTimeTicks":1000000000,"MediaSources":[{"Id":"e","Container":"mp4","MediaStreams":[{"Type":"Audio","Index":%d,"Language":"jpn","DisplayTitle":"Japanese"},{"Type":"Audio","Index":%d,"Language":"eng","DisplayTitle":"English"}]}]}`, n, n, n, n, n+10)
		}
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/PlaybackInfo") && strings.Contains(string(raw), "mp4,m4v"):
			io.WriteString(w, `{"PlaySessionId":"p1","MediaSources":[{"Id":"e","SupportsDirectPlay":true}]}`)
		case strings.HasSuffix(p, "/PlaybackInfo"):
			io.WriteString(w, `{"PlaySessionId":"p2","MediaSources":[{"Id":"e","TranscodingUrl":"/videos/e/master.m3u8?a=1&SegmentContainer=ts"}]}`)
		case p == "/videos/e/master.m3u8":
			text := "#EXTM3U\n"
			for n := range 10 {
				text += fmt.Sprintf("#EXTINF:10.0,\nhls/%d.ts\n", n)
			}
			io.WriteString(w, text+"#EXT-X-ENDLIST\n")
		case strings.HasPrefix(p, "/videos/e/hls/"):
			io.WriteString(w, strings.TrimPrefix(p, "/videos/e/hls/")+" ")
		case strings.HasSuffix(p, "/stream"):
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("the whole film"))
		case p == "/Shows/s1/Episodes":
			io.WriteString(w, `{"Items":[`+episode(1)+`,`+episode(2)+`]}`)
		case p == "/Items" && r.URL.Query().Get("Ids") == "s1":
			io.WriteString(w, `{"Items":[{"Id":"s1","Type":"Series","Name":"Show"}]}`)
		case p == "/Items":
			io.WriteString(w, `{"Items":[`+episode(int(r.URL.Query().Get("Ids")[1]-'0'))+`]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(jelly.Close)
	a, _, call = inApp(t, object{"type": "jellyfin", "name": "Den", "url": jelly.URL, "token": "t", "userId": "u"})
	return call, a.local.has.Connections[0].ID, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(said, "\n") }, a
}

type castSeen struct {
	TVs []struct {
		ID, Name, How string
		State         *struct {
			ID, Title, Audio   string
			At, Length, Volume float64
			Paused             bool
			Quality            int
		}
	}
}

func castUntil(t *testing.T, call func(int, string, any) string, what string, ok func(castSeen) bool) (s castSeen) {
	t.Helper()
	for range 300 {
		s = castSeen{}
		json.Unmarshal([]byte(call(200, "/api/cast", nil)), &s)
		if ok(s) {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	raw, _ := json.Marshal(s)
	t.Fatalf("never %s: %s", what, raw)
	return
}

func TestChromecast(t *testing.T) {
	b := newBox(t)
	call, den, told, a := castHome(t)
	// Heard on the network, by asking from here
	mouth, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mouth.Close()
	defer func(c, d string) { castGroup, dlnaGroup = c, d }(castGroup, dlnaGroup)
	castGroup, dlnaGroup = mouth.LocalAddr().String(), "127.0.0.1:9"
	_, port, _ := net.SplitHostPort(b.at)
	var n int
	fmt.Sscan(port, &n)
	go func() {
		buf := make([]byte, 2000)
		for {
			got, who, err := mouth.ReadFrom(buf)
			if err != nil {
				return
			}
			if strings.Contains(string(buf[:got]), "_googlecast") {
				mouth.WriteTo(aloud("abc123", "Living Room", "Chromecast Ultra", 4101, n), who)
			}
		}
	}()
	if got := call(200, "/api/cast?look=wait", nil); !strings.Contains(got, `"name":"Living Room"`) || strings.Contains(got, "127.0.0.1") {
		t.Fatal(got)
	}
	call(400, "/api/cast/play", object{"tv": "nobody", "server": den, "id": "e1"})
	call(200, "/api/cast/play", object{"tv": "abc123", "server": den, "id": "e1", "at": 30, "audio": "11"})
	s := castUntil(t, call, "playing the plain way", func(s castSeen) bool {
		return len(s.TVs) == 1 && s.TVs[0].State != nil && !s.TVs[0].State.Paused && s.TVs[0].State.Quality == 8000
	})
	if st := s.TVs[0].State; st.At < 30 || st.At > 32 || st.Title != "Show  S1 E1  Part 1" || st.Length != 100 || st.Volume != .4 || st.Audio != "11" {
		t.Errorf("%+v", st)
	}
	b.mu.Lock()
	if len(b.loads) != 2 || b.loads[0]["contentType"] != "video/mp4" || b.loads[1]["contentType"] != "application/vnd.apple.mpegurl" || b.loads[1]["hlsVideoSegmentFormat"] != "mpeg2_ts" || b.loads[1]["currentTime"] != 30. {
		t.Errorf("what it can't play has to come another way: %+v", b.loads)
	}
	at, _ := url.Parse(b.loads[1]["contentId"].(string))
	b.mu.Unlock()
	if at.Path != "/videos/e/master.m3u8" || at.Query().Get("api_key") != "t" {
		t.Error("it has to come straight from the media server", at)
	}
	do := func(o object) { call(200, "/api/cast/do", object{"to": []string{"abc123"}, "order": o}) }
	do(object{"do": "pause"})
	castUntil(t, call, "paused", func(s castSeen) bool { return s.TVs[0].State.Paused })
	do(object{"do": "seek", "at": 60})
	do(object{"do": "volume", "to": .7})
	do(object{"do": "play"})
	castUntil(t, call, "further on", func(s castSeen) bool { st := s.TVs[0].State; return st.At >= 60 && !st.Paused && st.Volume == .7 })
	// Its line breaks, and the film goes on there
	b.mu.Lock()
	for _, l := range b.lines {
		l.Close()
	}
	b.place = 80
	b.mu.Unlock()
	castUntil(t, call, "back in touch", func(s castSeen) bool { return len(s.TVs) == 1 && s.TVs[0].State != nil && s.TVs[0].State.At >= 80 })
	// The next episode, in the same language, and then the end
	b.mu.Lock()
	b.state, b.idle = "IDLE", "FINISHED"
	b.mu.Unlock()
	castUntil(t, call, "the next episode", func(s castSeen) bool {
		return s.TVs[0].State != nil && s.TVs[0].State.ID == "e2" && s.TVs[0].State.Audio == "12"
	})
	b.mu.Lock()
	b.state, b.idle = "IDLE", "FINISHED"
	b.mu.Unlock()
	castUntil(t, call, "over", func(s castSeen) bool { return len(s.TVs) == 1 && s.TVs[0].State == nil })
	for range 100 {
		if strings.Count(told(), "/Stopped") >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := told(); !strings.Contains(got, `"ItemId":"e1"`) || !strings.Contains(got, `"PositionTicks":1000000000`) {
		t.Error("the media server has to hear how far they came: " + got)
	}
	call(400, "/api/cast/do", object{"to": []string{"abc123"}, "order": object{"do": "pause"}})
	// Stopped from here
	call(200, "/api/cast/play", object{"tv": "abc123", "server": den, "id": "e1"})
	do(object{"do": "stop"})
	castUntil(t, call, "stopped", func(s castSeen) bool { return s.TVs[0].State == nil })
	showing := func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.app }
	for n := 0; showing(); n++ { // it's told a moment later
		if n == 100 {
			t.Fatal("the TV has to go back to what it was")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if a.casts.door != nil {
		t.Error("a Chromecast needs no way to this device")
	}
}

func TestDLNA(t *testing.T) {
	var mu sync.Mutex
	state, film, place, volume, asked := "NO_MEDIA_PRESENT", "", 0., 20, []string{}
	field := func(body, name string) string {
		m := regexp.MustCompile(`(?s)<` + name + `>(.*?)</` + name + `>`).FindStringSubmatch(body)
		if m == nil {
			return ""
		}
		return strings.NewReplacer("&#34;", `"`, "&lt;", "<", "&gt;", ">", "&amp;", "&", "&#xA;", "\n").Replace(m[1])
	}
	screen := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/about.xml" {
			io.WriteString(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>Bedroom &amp; TV</friendlyName><modelName>QE55</modelName><UDN>uuid:tv-1</UDN><serviceList>
<service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/play</controlURL></service><service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType><controlURL>sound</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><controlURL>/cm</controlURL></service></serviceList></device></root>`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_, what, _ := strings.Cut(strings.Trim(r.Header.Get("SOAPAction"), `"`), "#")
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, what)
		out := ""
		switch what {
		case "GetProtocolInfo":
			out = "<Sink>http-get:*:video/mp4:*,http-get:*:video/x-matroska:*</Sink>"
		case "SetAVTransportURI":
			film, place = field(string(raw), "CurrentURI"), 0
			if about := field(string(raw), "CurrentURIMetaData"); !strings.Contains(about, "<dc:title>Show  S1 E1  Part 1</dc:title>") {
				t.Error("about the film: " + about)
			}
		case "Play":
			state = "PLAYING"
			if place == 0 {
				place = 1
			}
		case "Pause":
			state = "PAUSED_PLAYBACK"
		case "Stop":
			state = "STOPPED"
		case "Seek":
			if strings.HasSuffix(film, ".ts") {
				w.WriteHeader(500)
				return
			}
			place = dlnaSeconds(field(string(raw), "Target"))
		case "GetTransportInfo":
			out = "<CurrentTransportState>" + state + "</CurrentTransportState>"
		case "GetPositionInfo":
			out = "<TrackDuration>0:01:40</TrackDuration><RelTime>" + dlnaClock(place) + "</RelTime>"
		case "GetVolume":
			out = fmt.Sprintf("<CurrentVolume>%d</CurrentVolume>", volume)
		case "SetVolume":
			fmt.Sscan(field(string(raw), "DesiredVolume"), &volume)
		}
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="x">%s</u:%sResponse></s:Body></s:Envelope>`, what, out, what)
	}))
	defer screen.Close()
	call, den, _, a := castHome(t)
	one, ok := dlnaTV(t.Context(), screen.URL+"/about.xml")
	if !ok || one.Name != "Bedroom & TV" || one.ID != "tv-1" || one.volume != screen.URL+"/sound" {
		t.Fatalf("%+v", one)
	}
	one.seen = time.Now()
	a.casts.tvs[one.ID] = one
	call(200, "/api/cast/play", object{"tv": "tv-1", "server": den, "id": "e1", "at": 40})
	s := castUntil(t, call, "playing", func(s castSeen) bool {
		return s.TVs[0].State != nil && !s.TVs[0].State.Paused && s.TVs[0].State.At >= 40
	})
	if s.TVs[0].State.Volume != .2 {
		t.Errorf("%+v", s.TVs[0].State)
	}
	mu.Lock()
	first := film
	mu.Unlock()
	if !strings.Contains(first, "/Videos/e1/stream?") || !strings.Contains(first, "static=true") {
		t.Error("the file itself, from its server: " + first)
	}
	do := func(o object) { call(200, "/api/cast/do", object{"to": []string{"tv-1"}, "order": o}) }
	do(object{"do": "seek", "at": 70})
	castUntil(t, call, "further on", func(s castSeen) bool { return s.TVs[0].State.At >= 70 })
	// Converted: that's a list of pieces, which such a TV doesn't know, so it gets them from here as one
	a.casts.mu.Lock()
	c := a.casts.playing["tv-1"]
	a.casts.mu.Unlock()
	c.mu.Lock()
	c.plain = true
	c.mu.Unlock()
	do(object{"do": "quality", "to": 4000})
	castUntil(t, call, "converted", func(s castSeen) bool { mu.Lock(); defer mu.Unlock(); return strings.HasSuffix(film, "/film.ts") })
	mu.Lock()
	second := film
	mu.Unlock()
	res, err := http.Get(second)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(raw) != "7.ts 8.ts 9.ts " {
		t.Errorf("from where they were on: %q", raw)
	}
	castUntil(t, call, "the right place", func(s castSeen) bool { return s.TVs[0].State.At >= 71 && s.TVs[0].State.At < 74 })
	do(object{"do": "seek", "at": 20})
	castUntil(t, call, "back again", func(s castSeen) bool { return s.TVs[0].State.At >= 20 && s.TVs[0].State.At < 24 })
	if res, err := http.Get(strings.Replace(second, c.key, "guess", 1)); err != nil || res.StatusCode != 404 {
		t.Error("only who knows the address gets the film")
	}
	do(object{"do": "stop"})
	castUntil(t, call, "stopped", func(s castSeen) bool { return s.TVs[0].State == nil })
	if res, err := http.Get(second); err != nil || res.StatusCode != 404 {
		t.Error("and only while it plays")
	}
}

// A film that a TV couldn't play says nothing about one of another kind, nor about what someone chose.
func TestCastQuality(t *testing.T) {
	file := func(video, hdr string) *Item { return &Item{File: &File{Container: "mkv", Video: video, Range: hdr}} }
	for _, x := range []struct {
		a, b *Item
		same bool
	}{{file("hevc", "HDR10"), file("hevc", "HDR10"), true}, {file("hevc", "HDR10"), file("h264", ""), false}, {file("hevc", "HDR10"), &Item{}, false}} {
		if sameFormat(x.a, x.b) != x.same {
			t.Error(x.a.File, x.b.File)
		}
	}
	c := &casting{plain: true}
	if c.kbps() != 8000 || c.want.Kbps != 0 {
		t.Error("the plain way became what they chose")
	}
	if c.plain = false; c.kbps() != 0 {
		t.Error("the next film stays small")
	}
	c.plain, c.want.Kbps = true, 1500
	if c.kbps() != 1500 {
		t.Error("they chose less")
	}
}
