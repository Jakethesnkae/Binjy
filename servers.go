package main

// Adapters that give Plex, Jellyfin, Emby and Silo one shape.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxKbps = 12000

// quality keeps a wanted bitrate within what makes sense; 0 means the best.
func quality(kbps int) int {
	if kbps <= 0 || kbps > maxKbps {
		return maxKbps
	}
	return max(kbps, 500)
}

// Connection is one person's sign-in to one media server.
type Connection struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Token  string `json:"token"`
	UserID string `json:"userId"` // the person's id on a Jellyfin, Emby or Silo server
	// Trusted connections may point into the home network: the owner added them, or uses the same address.
	Trusted bool `json:"trusted"`
}

func (c *Connection) Conn() *Connection { return c }

type Card struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Sub        string `json:"sub"`
	Code       string `json:"code"`
	Percent    int    `json:"percent"`
	Poster     string `json:"poster"`
	Library    string `json:"library,omitempty"` // known for the rows about one library
	Server     string `json:"server"`
	ServerName string `json:"serverName"`
}

type Library struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Server     string `json:"server"`
	ServerName string `json:"serverName"`
}

type Row struct {
	Title      string `json:"title"`
	ServerName string `json:"serverName"`
	Items      []Card `json:"items"`
}

type Track struct {
	Lang    string `json:"lang"`
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

type Episode struct {
	ID      string `json:"id"`
	Season  *int   `json:"season"`
	Episode *int   `json:"episode"`
	Title   string `json:"title"`
}

type Item struct {
	Card
	Overview string    `json:"overview"`
	Resume   float64   `json:"resume"`
	Length   float64   `json:"length"`
	Rated    string    `json:"rated"`
	Episodes []Episode `json:"episodes"`
	Audio    []Track   `json:"audio"`
	Subs     []Track   `json:"subs"`
}

type Watching struct {
	Card
	User   string `json:"user"`
	Device string `json:"device"`
	Paused bool   `json:"paused"`
}

// Play is one viewer's stream. Entry is the only address whose query is allowed;
// Prefix is the only folder below which further pieces may be fetched.
type Play struct {
	Entry, Prefix, Session, Device string
	HLS                            bool
	on                             Adapter
	used                           time.Time
}

type RowJob func(context.Context) ([]Row, error)

type Adapter interface {
	Conn() *Connection
	Headers(device string) http.Header
	Libraries(context.Context) ([]Library, error)
	Rows([]Library) []RowJob
	Items(ctx context.Context, library, kind string, start, size int) ([]Card, error)
	Search(context.Context, string) ([]Card, error)
	Item(context.Context, string) (*Item, error)
	// Picture sizes: "" is a poster, "wide" fills the screen, "card" is a small wide one, "still" is an episode's own picture, "logo" the title as artwork.
	Picture(id, size string) string
	Play(ctx context.Context, id, audio, sub, device string, kbps int) (*Play, error)
	Ping(context.Context, *Play) error
	Stop(context.Context, *Play) error
	Playing(context.Context) ([]Watching, error)
}

func adapterFor(c Connection) Adapter {
	if c.Type == "plex" {
		return &Plex{c}
	}
	return &EmbyFamily{c}
}

func isHTTP(u string) bool {
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// ---------- requests

// statusError is a media server's refusal. userError is safe to show as written.
type statusError int

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d", int(e)) }

type userError string

func (e userError) Error() string { return string(e) }

func newClient(dialer *net.Dialer) *http.Client {
	return &http.Client{
		Transport: &http.Transport{DialContext: dialer.DialContext, ResponseHeaderTimeout: 60 * time.Second, MaxIdleConnsPerHost: 32, IdleConnTimeout: 90 * time.Second},
		// Redirects are never followed: the server token would go along to wherever they point.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var (
	anywhere = newClient(&net.Dialer{Timeout: 10 * time.Second})
	// outside is for servers that invited people add. Without it, a made-up "server" could make Watchcloud
	// read pages from the owner's home network.
	outside = newClient(&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ip, err := netip.ParseAddrPort(address)
		if err != nil || !publicAddress(ip.Addr().Unmap()) {
			return userError("That address is on a private network. Only the owner can add it first")
		}
		return nil
	}})
	carrierNAT = netip.MustParsePrefix("100.64.0.0/10") // also Tailscale
)

func publicAddress(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !carrierNAT.Contains(ip)
}

func (c *Connection) client() *http.Client {
	if c.Trusted {
		return anywhere
	}
	return outside
}

func send(ctx context.Context, client *http.Client, method, address string, h http.Header, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header[k] = v
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// fetch reads a JSON answer into out, which may be nil.
func fetch(ctx context.Context, client *http.Client, method, address string, h http.Header, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := send(ctx, client, method, address, h, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return statusError(res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// explain never returns an address, because those can hold a token.
func explain(err error) string {
	var status statusError
	var user userError
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &user):
		return string(user)
	case errors.As(err, &status):
		switch status {
		case 401:
			return "It no longer accepts this sign-in. Connect it again under Settings"
		case 403:
			return "This sign-in isn't allowed to do that"
		case 404:
			return "Not found on the server"
		}
		return fmt.Sprintf("The server answered HTTP %d", int(status))
	case errors.As(err, &syntax), errors.As(err, &kind), errors.Is(err, io.EOF):
		return "Unexpected answer from the server"
	}
	return "Couldn't reach the server"
}

// ---------- shared pieces

func percent(position, duration float64) int {
	if position <= 0 || duration <= 0 {
		return 0
	}
	return int(math.Min(100, math.Round(100*position/duration)))
}

func newCard(id, kind, title, sub, poster string) Card {
	if title == "" {
		title = "Unknown"
	}
	if poster == "" {
		poster = id
	}
	return Card{ID: id, Kind: kind, Title: title, Sub: sub, Poster: poster}
}

func episodeCode(season, episode *int) string {
	if season == nil || episode == nil {
		return ""
	}
	return fmt.Sprintf("S%d E%d", *season, *episode)
}

func year(y int) string {
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
}

// recentRows makes one job per library, so a broken library never hides the others.
func recentRows(libraries []Library, recent func(context.Context, Library) ([]Card, error)) []RowJob {
	jobs := []RowJob{}
	for _, l := range libraries {
		jobs = append(jobs, func(ctx context.Context) ([]Row, error) {
			items, err := recent(ctx, l)
			for i := range items {
				items[i].Library = l.ID
			}
			return []Row{{Title: "Recently Added in " + l.Title, Items: items}}, err
		})
	}
	return jobs
}

// ---------- Plex

type Plex struct{ Connection }

type plexItem struct {
	LibrarySectionID                                                                                      json.Number
	ContentRating                                                                                         string
	Type, RatingKey, Title, ParentRatingKey, ParentTitle, GrandparentTitle, GrandparentRatingKey, Summary string
	Year                                                                                                  int
	ParentIndex, Index                                                                                    *int
	ViewOffset, Duration                                                                                  float64
	Media                                                                                                 []plexMedia
	User                                                                                                  struct{ Title string }
	Player                                                                                                struct{ Product, State string }
}

type plexMedia struct {
	Bitrate                                         int
	Container, VideoCodec, AudioCodec, VideoProfile string
	Part                                            []struct {
		ID     json.Number
		Key    string
		Stream []struct {
			ID                                 json.Number
			LanguageCode                       string
			StreamType                         int
			DisplayTitle, ExtendedDisplayTitle string
			Selected                           bool
		}
	}
}

type plexContainer struct {
	Directory []struct{ Key, Title, Type string }
	Metadata  []plexItem
	Hub       []struct {
		Title, Type string
		Metadata    []plexItem
	}
	GeneralDecisionCode int
	GeneralDecisionText string
}

func (p *Plex) Headers(device string) http.Header {
	h := http.Header{}
	h.Set("X-Plex-Token", p.Token)
	h.Set("X-Plex-Client-Identifier", device)
	h.Set("X-Plex-Product", "Watchcloud")
	h.Set("X-Plex-Platform", "Chrome")
	return h
}

func (p *Plex) get(ctx context.Context, path, device string, q url.Values) (*plexContainer, error) {
	var out struct{ MediaContainer plexContainer }
	err := fetch(ctx, p.client(), "GET", p.URL+path+"?"+q.Encode(), p.Headers(device), nil, &out)
	return &out.MediaContainer, err
}

func plexCard(m plexItem) Card {
	var c Card
	switch m.Type {
	case "episode":
		c = newCard(m.RatingKey, "episode", m.GrandparentTitle, m.Title, m.GrandparentRatingKey)
		c.Code = episodeCode(m.ParentIndex, m.Index)
	case "season":
		return newCard(m.ParentRatingKey, "show", m.ParentTitle, m.Title, m.RatingKey)
	default:
		c = newCard(m.RatingKey, m.Type, m.Title, year(m.Year), "")
	}
	c.Percent, c.Library = percent(m.ViewOffset, m.Duration), m.LibrarySectionID.String()
	return c
}

func plexCards(ms []plexItem) []Card {
	cards := []Card{}
	for _, m := range ms {
		switch m.Type {
		case "movie", "show", "season", "episode":
			cards = append(cards, plexCard(m))
		}
	}
	return cards
}

func (p *Plex) Libraries(ctx context.Context) ([]Library, error) {
	c, err := p.get(ctx, "/library/sections", "watchcloud", nil)
	var out []Library
	for _, d := range c.Directory {
		if d.Type == "movie" || d.Type == "show" {
			out = append(out, Library{ID: d.Key, Title: d.Title, Kind: d.Type})
		}
	}
	return out, err
}

func (p *Plex) Rows(libraries []Library) []RowJob {
	return []RowJob{
		func(ctx context.Context) ([]Row, error) { return p.hubs(ctx, "/hubs/continueWatching") },
		func(ctx context.Context) ([]Row, error) {
			rows, err := p.hubs(ctx, "/hubs/promoted")
			if err != nil || len(rows) > 0 {
				return rows, err
			}
			for _, job := range recentRows(libraries, p.recent) {
				more, err := job(ctx)
				if err != nil {
					return rows, err
				}
				rows = append(rows, more...)
			}
			return rows, nil
		},
	}
}

// hubs reads the rows Plex shows on its own home page, collections included.
func (p *Plex) hubs(ctx context.Context, path string) ([]Row, error) {
	c, err := p.get(ctx, path, "watchcloud", url.Values{"count": {"20"}})
	if errors.Is(err, statusError(404)) { // older Plex versions
		return nil, nil
	}
	var rows []Row
	for _, h := range c.Hub {
		if items := plexCards(h.Metadata); len(items) > 0 {
			rows = append(rows, Row{Title: h.Title, Items: items})
		}
	}
	return rows, err
}

func (p *Plex) section(ctx context.Context, library, kind, sort string, start, size int) ([]Card, error) {
	c, err := p.get(ctx, "/library/sections/"+library+"/all", "watchcloud", url.Values{"type": {kind}, "sort": {sort},
		"X-Plex-Container-Start": {strconv.Itoa(start)}, "X-Plex-Container-Size": {strconv.Itoa(size)}})
	return plexCards(c.Metadata), err
}

func pickKind(kind, movie, other string) string {
	if kind == "movie" {
		return movie
	}
	return other
}

func (p *Plex) recent(ctx context.Context, l Library) ([]Card, error) {
	return p.section(ctx, l.ID, pickKind(l.Kind, "1", "4"), "addedAt:desc", 0, 20)
}

func (p *Plex) Items(ctx context.Context, library, kind string, start, size int) ([]Card, error) {
	return p.section(ctx, library, pickKind(kind, "1", "2"), "titleSort", start, size)
}

func (p *Plex) Search(ctx context.Context, text string) ([]Card, error) {
	c, err := p.get(ctx, "/hubs/search", "watchcloud", url.Values{"query": {text}, "limit": {"20"}})
	var out []Card
	for _, h := range c.Hub {
		if h.Type == "movie" || h.Type == "show" {
			out = append(out, plexCards(h.Metadata)...)
		}
	}
	return out, err
}

func (p *Plex) metadata(ctx context.Context, id string) (plexItem, error) {
	c, err := p.get(ctx, "/library/metadata/"+id, "watchcloud", nil)
	if err == nil && len(c.Metadata) == 0 {
		err = statusError(404)
	}
	if err != nil {
		return plexItem{}, err
	}
	return c.Metadata[0], nil
}

func (p *Plex) Item(ctx context.Context, id string) (*Item, error) {
	m, err := p.metadata(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &Item{Card: plexCard(m), Overview: m.Summary, Resume: m.ViewOffset / 1000, Length: m.Duration / 1000, Rated: m.ContentRating, Episodes: []Episode{}, Audio: []Track{}, Subs: []Track{}}
	if m.Type == "show" {
		c, err := p.get(ctx, "/library/metadata/"+id+"/allLeaves", "watchcloud", nil)
		if err != nil {
			return nil, err
		}
		for _, e := range c.Metadata {
			out.Episodes = append(out.Episodes, Episode{e.RatingKey, e.ParentIndex, e.Index, e.Title})
		}
		return out, nil
	}
	if len(m.Media) > 0 && len(m.Media[0].Part) > 0 {
		for _, t := range m.Media[0].Part[0].Stream {
			track := Track{ID: t.ID.String(), Label: t.ExtendedDisplayTitle, Default: t.Selected, Lang: t.LanguageCode}
			if track.Label == "" {
				track.Label = t.DisplayTitle
			}
			switch t.StreamType {
			case 2:
				out.Audio = append(out.Audio, track)
			case 3:
				out.Subs = append(out.Subs, track)
			}
		}
	}
	return out, nil
}

func (p *Plex) Picture(id, size string) string {
	width, height, art := "300", "450", "thumb"
	switch size {
	case "wide":
		width, height, art = "1280", "720", "art"
	case "card":
		width, height, art = "480", "270", "art"
	case "still":
		width, height = "480", "270"
	case "logo":
		width, height, art = "640", "260", "clearLogo"
	}
	q := url.Values{"width": {width}, "height": {height}, "minSize": {"1"}, "upscale": {"1"}, "url": {"/library/metadata/" + id + "/" + art}}
	if size == "logo" {
		q.Set("format", "png") // keeps it see-through
		q.Set("minSize", "0")
	}
	return "/photo/:/transcode?" + q.Encode()
}

const plexTranscode = "/video/:/transcode/universal/"

func (p *Plex) Play(ctx context.Context, id, audio, sub, device string, kbps int) (*Play, error) {
	m, err := p.metadata(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(m.Media) == 0 || len(m.Media[0].Part) == 0 {
		return nil, userError("The server found nothing playable")
	}
	media, part := m.Media[0], m.Media[0].Part[0]
	firstAudio := ""
	for _, t := range part.Stream {
		if t.StreamType == 2 {
			firstAudio = t.ID.String()
			break
		}
	}
	// Plex has no per-play track choice: it remembers the choice on the token owner's account.
	choice := url.Values{"subtitleStreamID": {"0"}}
	if sub != "" {
		choice.Set("subtitleStreamID", sub)
	}
	if audio != "" {
		choice.Set("audioStreamID", audio)
	}
	if err := fetch(ctx, p.client(), "PUT", p.URL+"/library/parts/"+part.ID.String()+"?"+choice.Encode(), p.Headers(device), nil, nil); err != nil {
		return nil, err
	}
	if media.Container == "mp4" && media.VideoCodec == "h264" && (media.AudioCodec == "aac" || media.AudioCodec == "mp3") &&
		!strings.Contains(media.VideoProfile, "10") && (audio == "" || firstAudio == "" || audio == firstAudio) && sub == "" && (kbps == maxKbps || media.Bitrate <= kbps) {
		return &Play{Entry: part.Key}, nil
	}
	size := "1920x1080"
	if kbps < 2500 {
		size = "854x480"
	} else if kbps < 6000 {
		size = "1280x720"
	}
	q := url.Values{
		"path": {"/library/metadata/" + id}, "mediaIndex": {"0"}, "partIndex": {"0"}, "protocol": {"hls"}, "fastSeek": {"1"},
		"directPlay": {"0"}, "directStream": {"1"}, "directStreamAudio": {"1"}, "subtitles": {"none"},
		"maxVideoBitrate": {strconv.Itoa(kbps)}, "videoQuality": {"100"}, "videoResolution": {size}, "hasMDE": {"1"}, "session": {device},
		"X-Plex-Client-Profile-Extra": {"add-transcode-target(type=videoProfile&context=streaming&protocol=hls&container=mpegts&videoCodec=h264&audioCodec=aac)" +
			"+add-limitation(scope=videoCodec&scopeName=h264&type=upperBound&name=video.bitDepth&value=8)"},
	}
	if sub != "" {
		q.Set("subtitles", "burn")
	}
	decision, err := p.get(ctx, plexTranscode+"decision", device, q)
	if err != nil {
		return nil, err
	}
	if decision.GeneralDecisionCode >= 2000 {
		return nil, userError("Plex refused to play this: " + decision.GeneralDecisionText)
	}
	return &Play{Entry: plexTranscode + "start.m3u8?" + q.Encode(), Prefix: plexTranscode + "session/" + device + "/", Session: device, HLS: true}, nil
}

func (p *Plex) tell(ctx context.Context, what string, play *Play) error {
	if play.Session == "" {
		return nil
	}
	return fetch(ctx, p.client(), "GET", p.URL+plexTranscode+what+"?session="+play.Session, p.Headers(play.Device), nil, nil)
}
func (p *Plex) Ping(ctx context.Context, play *Play) error { return p.tell(ctx, "ping", play) }
func (p *Plex) Stop(ctx context.Context, play *Play) error { return p.tell(ctx, "stop", play) }

func (p *Plex) Playing(ctx context.Context) ([]Watching, error) {
	c, err := p.get(ctx, "/status/sessions", "watchcloud", nil)
	var out []Watching
	for _, m := range c.Metadata {
		if m.RatingKey != "" {
			out = append(out, Watching{plexCard(m), m.User.Title, m.Player.Product, m.Player.State == "paused"})
		}
	}
	return out, err
}

// ---------- Jellyfin, Emby and Silo

type EmbyFamily struct{ Connection }

type embyItem struct {
	OfficialRating                 string
	ID                             string `json:"Id"`
	Type, Name, SeriesName         string
	SeriesID                       string `json:"SeriesId"`
	Overview                       string
	ProductionYear                 int
	ParentIndexNumber, IndexNumber *int
	RunTimeTicks                   float64
	MediaSources                   []embySource
	UserData                       struct{ PlayedPercentage, PlaybackPositionTicks float64 }
}

type embySource struct {
	ID                                                  string `json:"Id"`
	SupportsDirectPlay                                  bool
	TranscodingURL                                      string `json:"TranscodingUrl"`
	DefaultAudioStreamIndex, DefaultSubtitleStreamIndex *int
	MediaStreams                                        []struct {
		Type, DisplayTitle, Language string
		Index                        int
	}
}

type object = map[string]any

// browserProfile says what a browser can play as is. Everything else becomes H.264/AAC, with subtitles drawn into the picture.
var browserProfile = func() object {
	subs := []object{}
	for _, f := range []string{"ass", "ssa", "srt", "subrip", "vtt", "webvtt", "mov_text", "pgssub", "pgs", "dvdsub", "dvbsub"} {
		subs = append(subs, object{"Format": f, "Method": "Encode"})
	}
	return object{
		"MaxStreamingBitrate": maxKbps * 1000,
		"DirectPlayProfiles":  []object{{"Type": "Video", "Container": "mp4,m4v", "VideoCodec": "h264", "AudioCodec": "aac,mp3"}},
		"TranscodingProfiles": []object{{"Type": "Video", "Container": "ts", "Protocol": "hls", "Context": "Streaming", "VideoCodec": "h264",
			"AudioCodec": "aac", "MaxAudioChannels": "2", "MinSegments": 1, "BreakOnNonKeyFrames": false}},
		"CodecProfiles": []object{
			{"Type": "Video", "Codec": "h264", "Conditions": []object{{"Condition": "LessThanEqual", "Property": "VideoBitDepth", "Value": "8", "IsRequired": false}}},
			{"Type": "VideoAudio", "Conditions": []object{{"Condition": "Equals", "Property": "IsSecondaryAudio", "Value": "false", "IsRequired": false}}}},
		"SubtitleProfiles":  subs,
		"ContainerProfiles": []object{},
	}
}()

func (e *EmbyFamily) Headers(device string) http.Header {
	who := fmt.Sprintf(`MediaBrowser Client="Watchcloud", Device="Browser", DeviceId="%s", Version="3.0"`, device)
	h := http.Header{}
	// Jellyfin is dropping X-Emby-Token; Emby expects it.
	if e.Type == "emby" {
		h.Set("X-Emby-Token", e.Token)
		h.Set("X-Emby-Authorization", who)
	} else {
		h.Set("Authorization", who+`, Token="`+e.Token+`"`)
	}
	return h
}

func (e *EmbyFamily) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("userId", e.UserID)
	return fetch(ctx, e.client(), "GET", e.URL+path+"?"+q.Encode(), e.Headers("watchcloud"), nil, out)
}

func embyCard(i embyItem) Card {
	c := newCard(i.ID, "movie", i.Name, year(i.ProductionYear), "")
	switch i.Type {
	case "Episode":
		c = newCard(i.ID, "episode", i.SeriesName, i.Name, i.SeriesID)
		c.Code = episodeCode(i.ParentIndexNumber, i.IndexNumber)
	case "Series":
		c.Kind = "show"
		return c // its percentage counts watched episodes, not a place to resume
	}
	c.Percent = percent(i.UserData.PlayedPercentage, 100)
	return c
}

// own picks the path about the signed-in person: Emby keeps the older spelling.
func (e *EmbyFamily) own(emby, others string) string {
	if e.Type == "emby" {
		return "/Users/" + e.UserID + emby
	}
	return others
}

func (e *EmbyFamily) Libraries(ctx context.Context) ([]Library, error) {
	var views struct {
		Items []struct {
			ID                   string `json:"Id"`
			Name, CollectionType string
		}
	}
	err := e.get(ctx, e.own("/Views", "/UserViews"), url.Values{}, &views)
	var out []Library
	for _, f := range views.Items {
		switch f.CollectionType {
		case "movies":
			out = append(out, Library{ID: f.ID, Title: f.Name, Kind: "movie"})
		case "tvshows":
			out = append(out, Library{ID: f.ID, Title: f.Name, Kind: "show"})
		}
	}
	return out, err
}

func (e *EmbyFamily) list(ctx context.Context, q url.Values) ([]Card, error) {
	var page struct{ Items []embyItem }
	q.Set("Recursive", "true")
	err := e.get(ctx, "/Items", q, &page)
	return embyCards(page.Items), err
}

func embyCards(items []embyItem) []Card {
	out := []Card{}
	for _, i := range items {
		out = append(out, embyCard(i))
	}
	return out
}

func (e *EmbyFamily) Rows(libraries []Library) []RowJob {
	resume := func(ctx context.Context) ([]Row, error) {
		var page struct{ Items []embyItem }
		err := e.get(ctx, e.own("/Items/Resume", "/UserItems/Resume"), url.Values{"MediaTypes": {"Video"}, "Limit": {"20"}}, &page)
		return []Row{{Title: "Continue Watching", Items: embyCards(page.Items)}}, err
	}
	return append([]RowJob{resume}, recentRows(libraries, func(ctx context.Context, l Library) ([]Card, error) {
		return e.list(ctx, url.Values{"ParentId": {l.ID}, "IncludeItemTypes": {pickKind(l.Kind, "Movie", "Episode")},
			"SortBy": {"DateCreated"}, "SortOrder": {"Descending"}, "Limit": {"20"}})
	})...)
}

func (e *EmbyFamily) Items(ctx context.Context, library, kind string, start, size int) ([]Card, error) {
	return e.list(ctx, url.Values{"ParentId": {library}, "IncludeItemTypes": {pickKind(kind, "Movie", "Series")},
		"SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(size)}})
}

func (e *EmbyFamily) Search(ctx context.Context, text string) ([]Card, error) {
	return e.list(ctx, url.Values{"SearchTerm": {text}, "IncludeItemTypes": {"Movie,Series"}, "Limit": {"20"}})
}

func (e *EmbyFamily) Item(ctx context.Context, id string) (*Item, error) {
	var page struct{ Items []embyItem }
	if err := e.get(ctx, "/Items", url.Values{"Ids": {id}, "Fields": {"Overview,MediaSources,MediaStreams"}}, &page); err != nil {
		return nil, err
	}
	if len(page.Items) == 0 {
		return nil, statusError(404)
	}
	i := page.Items[0]
	out := &Item{Card: embyCard(i), Overview: i.Overview, Resume: i.UserData.PlaybackPositionTicks / 1e7, Length: i.RunTimeTicks / 1e7, Rated: i.OfficialRating, Episodes: []Episode{}, Audio: []Track{}, Subs: []Track{}}
	if out.Kind == "show" {
		page.Items = nil
		if err := e.get(ctx, "/Shows/"+id+"/Episodes", url.Values{}, &page); err != nil {
			return nil, err
		}
		for _, x := range page.Items {
			out.Episodes = append(out.Episodes, Episode{x.ID, x.ParentIndexNumber, x.IndexNumber, x.Name})
		}
		return out, nil
	}
	if len(i.MediaSources) > 0 {
		source := i.MediaSources[0]
		is := func(d *int, n int) bool { return d != nil && *d == n }
		for _, t := range source.MediaStreams {
			track := Track{ID: strconv.Itoa(t.Index), Label: t.DisplayTitle, Lang: t.Language}
			if track.Label == "" {
				track.Label = t.Language
			}
			if track.Label == "" {
				track.Label = "Track " + track.ID
			}
			switch t.Type {
			case "Audio":
				track.Default = is(source.DefaultAudioStreamIndex, t.Index)
				out.Audio = append(out.Audio, track)
			case "Subtitle":
				track.Default = is(source.DefaultSubtitleStreamIndex, t.Index)
				out.Subs = append(out.Subs, track)
			}
		}
	}
	return out, nil
}

func (e *EmbyFamily) Picture(id, size string) string {
	path := "/Items/" + id + "/Images/"
	switch size {
	case "wide":
		return path + "Backdrop?maxWidth=1280&quality=80"
	case "card":
		return path + "Backdrop?maxWidth=480&quality=80"
	case "still":
		return path + "Primary?maxWidth=480&quality=80"
	case "logo":
		return path + "Logo?maxWidth=640"
	}
	return path + "Primary?maxWidth=300&quality=85"
}

func (e *EmbyFamily) Play(ctx context.Context, id, audio, sub, device string, kbps int) (*Play, error) {
	body := object{"UserId": e.UserID, "DeviceProfile": browserProfile, "MaxStreamingBitrate": kbps * 1000, "AutoOpenLiveStream": true, "SubtitleStreamIndex": -1}
	for name, value := range map[string]string{"AudioStreamIndex": audio, "SubtitleStreamIndex": sub} {
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, userError("Unknown track")
		}
		body[name] = n
	}
	var info struct {
		PlaySessionID string `json:"PlaySessionId"`
		ErrorCode     string
		MediaSources  []embySource
	}
	if err := fetch(ctx, e.client(), "POST", e.URL+"/Items/"+id+"/PlaybackInfo", e.Headers(device), body, &info); err != nil {
		return nil, err
	}
	if len(info.MediaSources) == 0 {
		return nil, userError("The server found nothing playable")
	}
	source := info.MediaSources[0]
	if source.SupportsDirectPlay {
		q := url.Values{"static": {"true"}, "mediaSourceId": {source.ID}, "playSessionId": {info.PlaySessionID}}
		return &Play{Entry: "/Videos/" + id + "/stream?" + q.Encode(), Session: info.PlaySessionID}, nil
	}
	// Jellyfin writes the id with dashes here, so the allowed folder comes from its own address: /videos/<id>/
	folder := strings.SplitN(source.TranscodingURL, "/", 4)
	if len(folder) < 4 || folder[0] != "" {
		return nil, userError("The server can't convert this file for a browser")
	}
	return &Play{Entry: source.TranscodingURL, Prefix: "/" + folder[1] + "/" + folder[2] + "/", Session: info.PlaySessionID, HLS: true}, nil
}

// These servers restart a conversion themselves when the player asks for the next piece.
func (e *EmbyFamily) Ping(context.Context, *Play) error { return nil }

func (e *EmbyFamily) Stop(ctx context.Context, play *Play) error {
	q := url.Values{"deviceId": {play.Device}, "playSessionId": {play.Session}}
	return fetch(ctx, e.client(), "DELETE", e.URL+"/Videos/ActiveEncodings?"+q.Encode(), e.Headers(play.Device), nil, nil)
}

func (e *EmbyFamily) Playing(ctx context.Context) ([]Watching, error) {
	var sessions []struct {
		UserName, Client string
		NowPlayingItem   *embyItem
		PlayState        struct {
			PositionTicks float64
			IsPaused      bool
		}
	}
	err := e.get(ctx, "/Sessions", url.Values{}, &sessions)
	var out []Watching
	for _, x := range sessions {
		if x.NowPlayingItem != nil {
			c := embyCard(*x.NowPlayingItem)
			c.Percent = percent(x.PlayState.PositionTicks, x.NowPlayingItem.RunTimeTicks)
			out = append(out, Watching{c, x.UserName, x.Client, x.PlayState.IsPaused})
		}
	}
	return out, err
}
