package main

// Adapters that give Plex, Jellyfin, Emby and Silo one shape.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const convertKbps = 20000 // for video the server has to convert when no limit was chosen; as much as Plex itself gives 1080p

// Want is what one viewer asks for, and what their browser can do.
type Want struct {
	User                   string // whose account asks
	ID, Audio, Sub, Device string
	Kbps                   int       // 0 for the original, whatever its size
	Can                    []string  // formats the browser said it plays, on top of H.264 with AAC or MP3 in MP4. "nothing" means it couldn't play the file itself
	File                   string    // one of several files of a title, or "" for the first
	Draw                   bool      // the browser draws text subtitles itself
	Extra                  bool      // a trailer: nobody goes on with one later
	On                     string    // which of Mizly's apps asks: a key of screens
	trackers               *trackers // who to tell what was seen, or nil
	About                  string    // what else is known about that device, from aboutDevice
}

// screens is what a media server's own dashboard calls each of Mizly's apps.
var screens = map[string]string{"windows": "Windows app", "mac": "Mac app", "linux": "Linux app", "android": "Android app", "ios": "iPhone app", "tv": "Android TV app", "web": "Website"}

// screenOf tells them apart by what they call themselves.
func screenOf(r *http.Request) string {
	agent := r.UserAgent()
	has := func(s string) bool { return strings.Contains(agent, s) }
	switch {
	case has(" MizlyDesktop/") && has("Windows"):
		return "windows"
	case has(" MizlyDesktop/") && has("Mac OS X"):
		return "mac"
	case has(" MizlyDesktop/"):
		return "linux"
	case has(" MizlyApp/") && strings.HasSuffix(agent, " TV"):
		return "tv"
	case has(" MizlyApp/") && strings.HasSuffix(agent, " iOS"):
		return "ios"
	case has(" MizlyApp/"):
		return "android"
	}
	return "web"
}

// aboutDevice is what a media server's dashboard shows beside that: the name of the device, which its person or its app chose, the app's version, and the system and model it names itself.
func aboutDevice(agent, name string) string {
	first := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(agent); m != nil {
			return strings.ReplaceAll(strings.TrimSpace(m[1]), "_", ".")
		}
		return ""
	}
	about, model := url.Values{}, first(agentModel)
	if model == "K" || model == "TV" || model == "wv" { // a browser that keeps it to itself
		model = ""
	}
	name = short(strings.Map(func(c rune) rune {
		if c < ' ' || c > '~' || c == '"' { // it goes into a header, and a TV app's page can only send plain letters there
			return -1
		}
		return c
	}, strings.ReplaceAll(name, "’", "'")), 40)
	for k, v := range map[string]string{"name": cmp.Or(name, model), "model": model, "version": first(agentApp), "system": first(agentSystem)} {
		if v != "" {
			about.Set(k, v)
		}
	}
	return about.Encode()
}

var (
	agentApp    = regexp.MustCompile(`Mizly(?:App|Desktop)/([\d.]+)`)
	agentSystem = regexp.MustCompile(`(?:Android|iPhone OS|CPU OS|Tizen) ([\d._]+)`) // Windows says 10 for 11 too
	agentModel  = regexp.MustCompile(`Android [\d.]+; ([\w .+()/-]{1,60}?)(?: Build/|; wv\)|\) AppleWebKit)`)
)

// screenName is the same for a play, which carries it behind its device id, with what aboutDevice found.
func screenName(device string) (on, name string, about url.Values) {
	_, on, _ = strings.Cut(device, ".")
	on, more, _ := strings.Cut(on, "?")
	about, _ = url.ParseQuery(more)
	return on, cmp.Or(about.Get("name"), screens[on], screens["web"]), about
}

func (w Want) can(format string) bool { return slices.Contains(w.Can, format) }

// plain says whether these subtitles are too much for the app's own player: Android's leaves out most of what styled ones ask for.
func (w Want) plain(codec string) bool {
	return w.can("simple subtitles") && (codec == "ass" || codec == "ssa")
}

// page is the same wish for the page's own player.
func (w Want) page() Want {
	w.Can = slices.DeleteFunc(slices.Clone(w.Can), func(f string) bool { return f == "everything" || f == "near" })
	return w
}

// hear is the sound for an app's own player, counted from 1. A TV's own takes no TrueHD or DTS, so there it's another one in the same language, and false if there's none.
func (w Want) hear(all []sound, n int) (int, bool) {
	easy := func(s sound) bool { return slices.Contains([]string{"aac", "mp3", "ac3", "eac3", "opus"}, s.codec) }
	if n == 0 || !w.can("simple sound") || easy(all[n-1]) {
		return n, true
	}
	for i, s := range all {
		if easy(s) && s.lang == all[n-1].lang && !extraSound.MatchString(s.label) {
			return i + 1, true
		}
	}
	return n, false
}

type sound struct{ codec, lang, label string }

var extraSound = regexp.MustCompile("(?i)comment|descri|narrat")

// among keeps the formats this browser can play.
func (w Want) among(always string, formats ...string) string {
	for _, f := range formats {
		if w.can(f) {
			always += "," + f
		}
	}
	return always
}

// Subtitles says where to find a text track for the browser to draw.
type Subtitles struct {
	URL    string
	Stream int      // which stream of a whole video file, or -1 for a file that is only subtitles
	Styled bool     // already in the ASS format, so its styling is kept as is
	Fonts  []string // where the server offers the file's fonts; a whole video file brings its own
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
	// Own connections are this person's sign-in, so their own browser may use it. Shared ones are somebody else's.
	Own  bool     `json:"own"`
	Home []string `json:"home"` // where it is inside its own home, and the address its home has on the internet
	user string   // whose apps can fetch from it, if it only answers at home
	// account is the Plex account of whoever uses this, or nil.
	account *Connection
	// Machine is what a Plex server calls itself. Only the apps keep it, because their network changes.
	Machine string            `json:"machine,omitempty"`
	files   http.RoundTripper // for what's on this device
}

func (c *Connection) Conn() *Connection { return c }

type Card struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Sub        string `json:"sub"`
	Code       string `json:"code"`
	Percent    int    `json:"percent"`
	Seen       bool   `json:"seen,omitempty"`
	Poster     string `json:"poster"`
	Library    string `json:"library,omitempty"` // known for the rows about one library
	Server     string `json:"server"`
	ServerName string `json:"serverName"`
	Order      string `json:"order,omitempty"` // what a library was sorted by, so the page can put several servers' lists together
	// IDs are what public film databases call it, like "tmdb:603". Two servers that agree on one have the same title.
	IDs   []string `json:"ids,omitempty"`
	Sound string   `json:"sound,omitempty"` // "EAC3", "DTS". Only Plex says it in lists
	Sharp string   `json:"sharp,omitempty"` // "4K", "1080p" and so on. Lists have no more about the file than its size
	// rated is for kids mode.
	rated string
}

type Library struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Server     string `json:"server"`
	ServerName string `json:"serverName"`
}

// Look is how someone wants to see a library: sorted by name with "", or by what is "added", "released" or "rating" with the highest first.
type Look struct {
	Sort, Genre string
	Unseen      bool   // only what they haven't watched
	From        string // the first letter, when it's sorted by name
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
	// From is where subtitles are that aren't inside the film, on their server.
	From string `json:"from,omitempty"`
	// Also says that these subtitles can show as a second language.
	Also  bool `json:"also,omitempty"`
	codec string
}

type Episode struct {
	ID      string `json:"id"`
	Season  *int   `json:"season"`
	Episode *int   `json:"episode"`
	Title   string `json:"title"`
	// SeasonID is what the server calls the season this is in.
	SeasonID string `json:"seasonId"`
	Seen     bool   `json:"seen"`
	Percent  int    `json:"percent"`
}

// Someone in a title: who they are and whom they play. Their picture is public, or one of the server's own by id.
type Someone struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Picture string `json:"picture,omitempty"`
	ID      string `json:"id,omitempty"`
}

// File says what is in a title's file. Never where it is.
type File struct {
	Container string `json:"container"`
	Video     string `json:"video"`
	Range     string `json:"range"` // like "HDR10", or "" for a normal picture
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Kbps      int    `json:"kbps"`
	Size      int64  `json:"size"`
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
	Year     int       `json:"year"`
	File     *File     `json:"file,omitempty"`
	People   []Someone `json:"people,omitempty"`
	Rating   *float64  `json:"rating,omitempty"` // this person's own, from 0 for none to 5. Only Plex has one
	Chapters []Chapter `json:"chapters"`
	Marks    []Mark    `json:"marks"`
	Scores   []Score   `json:"scores,omitempty"`
	Genres   []string  `json:"genres,omitempty"`
	By       []string  `json:"by,omitempty"` // who directed it
	Wrote    []string  `json:"wrote,omitempty"`
	Tagline  string    `json:"tagline,omitempty"`
	Trailer  *Trailer  `json:"trailer,omitempty"`
	Versions []Version `json:"versions,omitempty"` // when there are several files of it
	Version  string    `json:"version,omitempty"`  // which one this is about, if it isn't the first
}

// Version is one of several files of a title. Plex counts them, and the others give each a name of its own.
type Version struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Kbps   int    `json:"kbps"`
}

type fileKey struct{}

// aboutFile asks about one of several files of a title.
func aboutFile(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, fileKey{}, id)
}

// inFront puts the wanted one in front, where everything looks. Without such a one it all stays as it is.
func inFront[T any](all []T, is func(int, T) bool) ([]T, int) {
	for n, one := range all {
		if is(n, one) {
			return append([]T{one}, slices.Delete(slices.Clone(all), n, n+1)...), n
		}
	}
	return all, 0
}

// Score is what others think of a title, as the media server knows it.
type Score struct {
	From  string `json:"from"`
	Value string `json:"value"`
}

// Trailer is one the media server has, by its id there, or one on YouTube.
type Trailer struct {
	ID  string `json:"id,omitempty"`
	URL string `json:"url,omitempty"`
}

var youTube = regexp.MustCompile(`^https?://(?:www\.|m\.)?(?:youtube\.com/(?:watch\?(?:.*&)?v=|embed/|v/)|youtu\.be/)([\w-]{11})(?:[?&#].*)?$`)

// onYouTube makes the one address that a page may open.
func onYouTube(address string) *Trailer {
	if m := youTube.FindStringSubmatch(address); m != nil {
		return &Trailer{URL: "https://www.youtube.com/watch?v=" + m[1]}
	}
	return nil
}

func outOfTen(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

type Chapter struct {
	Title string  `json:"title"`
	At    float64 `json:"at"`
}

// Mark is a part people like to skip: "intro" or "credits".
type Mark struct {
	Kind string  `json:"kind"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

type Watching struct {
	Card
	User   string `json:"user"`
	Device string `json:"device"`
	Paused bool   `json:"paused"`
}

// Pick says which tracks inside the file a player of its own should take, counting from 1 within each kind. 0 is none.
type Pick struct {
	Audio int `json:"audio"`
	Sub   int `json:"sub"`
}

// Play is one viewer's stream. Entry is the only address whose query is allowed;
// Prefix is the only folder below which further pieces may be fetched.
type Play struct {
	Entry, Prefix, Session, Device string
	HLS                            bool
	How                            string // "original", "copy" (video untouched, repackaged) or "convert"
	Subs                           *Subtitles
	Why                            string // the server's own reason for not giving the original
	Cant                           string // the kind of picture this browser can't show, when that is why it is converted
	Pick                           *Pick  // set for a player that opens everything itself
	on                             Adapter
	user                           string // whose account asked for it
	used                           time.Time
	through                        bool // it has been let through Mizly
	began                          bool // someone is really watching: its player reported
	screen                         string
	kbps                           int       // about how much its video takes
	from                           string    // "direct" or "home" when the viewer gets it without Mizly
	last                           Place     // what its player said last
	heard                          time.Time // and when

	item       string
	asked      string // what Plex was asked to allow the original, so the viewer's own device can ask it again
	mine       bool   // the viewer's own sign-in, so the server may remember where they stopped
	telling    sync.Mutex
	trackers   *trackers // who to tell once it's been seen, or nil
	counting   sync.Once
	told, done bool // whether the server knows it started, and that it stopped
	looking    sync.Mutex
	looks      *Looks // nil until someone asked
}

// Place is where a viewer is, in seconds.
type Place struct {
	At, Length float64
	Paused     bool
	Told       bool // the viewer's own device told the media server already
}

// remember tells the media server where its own person is, for Continue Watching and for what they have seen.
func (p *Play) remember(ctx context.Context, at Place, stopped bool) error {
	p.track(at)
	p.telling.Lock() // so a late report never follows the last one
	defer p.telling.Unlock()
	if !p.mine || p.done || at.At < 0 || at.Length <= 0 || stopped && !p.told {
		return nil
	}
	state := "progress"
	if stopped {
		state = "stop"
	} else if !p.told {
		state = "start"
	}
	p.told, p.done = true, stopped
	return p.on.Remember(ctx, p, at, state)
}

type RowJob func(context.Context) ([]Row, error)

type Adapter interface {
	Conn() *Connection
	Headers(device string) http.Header
	Libraries(context.Context) ([]Library, error)
	Rows([]Library) []RowJob
	Items(ctx context.Context, library, kind string, look Look, start, size int) ([]Card, error)
	// Count says how many titles Items has in all.
	Count(ctx context.Context, library, kind string, look Look) (int, error)
	Genres(ctx context.Context, library, kind string) ([]string, error)
	Search(context.Context, string) ([]Card, error)
	More(ctx context.Context, what, of string) ([]Card, error)
	Item(context.Context, string) (*Item, error)
	// Picture sizes: "" is a poster, "wide" fills the screen, "card" is a small wide one, "still" is an episode's own picture, "logo" the title as artwork. With a 2 behind it, it is sharper: for phones and large screens. "wide3" is for the largest.
	Picture(id, size string) string
	Play(ctx context.Context, w Want) (*Play, error)
	// Pass signs a request in through its address, for a browser that goes to the server itself.
	Pass(device string) url.Values
	// Remember takes "start", "progress" or "stop".
	Remember(ctx context.Context, play *Play, at Place, state string) error
	// Looks finds the small pictures of a title.
	Looks(ctx context.Context, id string) (*Looks, error)
	// These two are for keeping a title on a device: whether the owner allows it, and where the file is.
	MayDownload(context.Context) (bool, error)
	Original(ctx context.Context, id string) (string, error)
	Ping(context.Context, *Play) error
	Stop(context.Context, *Play) error
	Playing(context.Context) ([]Watching, error)
	// Mark takes "watched", "unwatched", "forget" (out of Continue Watching), "save" or "unsave" (the watchlist) or "rate", with 0 to 5 stars.
	Mark(ctx context.Context, id, what string, stars float64) error
	// These three are for subtitles a title doesn't have yet. FindSubs takes one of subLanguages, and AddSub the ID of what was found.
	MayFindSubs(context.Context) (bool, error)
	FindSubs(ctx context.Context, id, lang string) ([]FoundSub, error)
	AddSub(ctx context.Context, id, found string) error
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

// noticeGone finds out within half a minute that a connection is dead, such as after changing from Wi-Fi to mobile data.
var noticeGone = net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 3}

func newClient(dialer *net.Dialer) *http.Client {
	return &http.Client{
		Transport: transport(dialer),
		// Redirects are never followed: the server token would go along to wherever they point.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var (
	anywhere = newClient(&net.Dialer{Timeout: 10 * time.Second, KeepAliveConfig: noticeGone})
	// outside is for servers that invited people add. Without it, a made-up "server" could make Mizly
	// read pages from the owner's home network.
	outside = newClient(&net.Dialer{Timeout: 10 * time.Second, KeepAliveConfig: noticeGone, Control: func(_, address string, _ syscall.RawConn) error {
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
	if c.files != nil {
		return &http.Client{Transport: c.files}
	}
	if id, at := c.home(); id != "" {
		return &http.Client{Transport: throughApp{c.user, c.Type, id, at}, CheckRedirect: outside.CheckRedirect}
	}
	if c.Trusted {
		return anywhere
	}
	return outside
}

// serverID is what the media server calls itself, whatever address it is reached at, or "".
func (c *Connection) serverID(ctx context.Context) string {
	id, _ := c.about(ctx)
	return id
}

// about is what the media server calls itself, and the addresses it says it has at home.
func (c *Connection) about(ctx context.Context) (string, []string) {
	var info struct {
		ID             string `json:"Id"`
		LocalAddress   string
		LocalAddresses []string
		MediaContainer struct{ MachineIdentifier string }
	}
	path := "/System/Info/Public"
	if c.Type == "plex" {
		path = "/identity"
	}
	if fetch(ctx, c.client(), "GET", c.URL+path, nil, nil, &info) != nil {
		return "", nil
	}
	id, at := info.ID+info.MediaContainer.MachineIdentifier, append(info.LocalAddresses, info.LocalAddress)
	if c.Type == "plex" {
		var servers struct {
			MediaContainer struct {
				Server []struct {
					Host, MachineIdentifier string
					Port                    json.Number
				}
			}
		}
		_ = fetch(ctx, c.client(), "GET", c.URL+"/servers", (&Plex{*c}).Headers("mizly"), nil, &servers) // without it, the apps still look for the server themselves
		for _, s := range servers.MediaContainer.Server {
			if s.MachineIdentifier == id {
				port := cmp.Or(s.Port.String(), "32400")
				at = append(at, "http://"+s.Host+":"+port)
				if _, cert, ok := strings.Cut(c.URL, "."); ok && strings.HasPrefix(c.URL, "https://") && strings.Contains(cert, ".plex.direct") { // Plex has a certificate for each address, so browsers can go there too
					cert, _, _ = strings.Cut(cert, ":")
					at = append(at, "https://"+strings.ReplaceAll(s.Host, ".", "-")+"."+cert+":"+port)
				}
			}
		}
	}
	return id, at
}

func send(ctx context.Context, client *http.Client, method, address string, h http.Header, body any) (*http.Response, error) {
	var reader io.Reader
	kind := "application/json"
	if f, ok := body.(form); ok {
		reader, kind = strings.NewReader(url.Values(f).Encode()), "application/x-www-form-urlencoded"
	} else if body != nil {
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
	req.Header.Set("User-Agent", "Mizly") // Go's own name is often turned away as a bot
	for k, v := range h {
		req.Header[k] = v
	}
	if body != nil {
		req.Header.Set("Content-Type", kind)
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

const mostAnswer = 32 << 20 // no list is bigger. Without this a made-up server could fill the memory, with very little to send because answers come packed

// limited gives an error where an answer goes on past the most it may be.
func limited(body io.ReadCloser) io.Reader { return http.MaxBytesReader(nil, body, mostAnswer) }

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
	return json.NewDecoder(limited(res.Body)).Decode(out)
}

// explain never returns an address, because those can hold a token.
func explain(err error) string {
	var status statusError
	var user userError
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	var gone *url.Error // it hung up before it said anything, which also ends as EOF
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
	case errors.As(err, &syntax), errors.As(err, &kind), errors.Is(err, io.EOF) && !errors.As(err, &gone):
		return "Unexpected answer from the server"
	case errors.Is(err, syscall.ENOSPC):
		return "The storage is full, so this couldn't be saved"
	case errors.Is(err, context.DeadlineExceeded):
		return "It took too long to answer. Refresh to try again"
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
	AddedAt                                                                                               int64
	OriginallyAvailableAt                                                                                 string
	AudienceRating                                                                                        float64
	Ratings                                                                                               []plexRating `json:"Rating"`
	Critics                                                                                               float64      `json:"rating"` // Plex sends both spellings here too
	RatingImage, AudienceRatingImage                                                                      string
	Extras                                                                                                struct {
		Metadata []struct{ RatingKey, Title, Subtype string }
	}
	ParentIndex, Index                    *int
	ViewCount, LeafCount, ViewedLeafCount int
	UserRating                            float64
	Genre                                 []struct{ Tag string }
	Director, Writer                      []struct{ Tag, Thumb string }
	Tagline                               string
	ChildCount                            json.Number // of a collection
	Thumb, Composite, PlaylistType        string
	Subtype                               string // what a collection is of
	Role                                  []struct{ Tag, Role, Thumb string }
	ViewOffset, Duration                  float64
	Media                                 []plexMedia
	GUID                                  string                `json:"guid"` // Plex sends both spellings
	GUIDs                                 []struct{ ID string } `json:"Guid"`
	User                                  struct{ Title string }
	Player                                struct{ Product, State string }
	Chapter                               []struct {
		Tag             string
		StartTimeOffset float64
	}
	Marker []struct {
		Type                           string
		StartTimeOffset, EndTimeOffset float64
	}
}

type plexRating struct {
	Image, Type string
	Value       float64
}

// scores names who gave each. Plex only says it by the picture that goes with it.
func (m plexItem) scores() (out []Score) {
	all := m.Ratings
	if len(all) == 0 {
		all = []plexRating{{m.RatingImage, "critic", m.Critics}, {m.AudienceRatingImage, "audience", m.AudienceRating}}
	}
	for _, r := range all {
		from, _, _ := strings.Cut(r.Image, "://")
		s := Score{map[string]string{"imdb": "IMDb", "themoviedb": "TMDB", "thetvdb": "TheTVDB", "rottentomatoes": "Rotten Tomatoes"}[from], outOfTen(r.Value)}
		if from == "rottentomatoes" {
			s.Value = fmt.Sprintf("%.0f%%", r.Value*10)
			if r.Type == "audience" {
				s.From = "RT audience"
			}
		}
		if s.From != "" && r.Value > 0 && !slices.ContainsFunc(out, func(o Score) bool { return o.From == s.From }) {
			out = append(out, s)
		}
	}
	return out
}

type plexMedia struct {
	Bitrate, Width, Height                          int
	Container, VideoCodec, AudioCodec, VideoProfile string
	Title                                           string // such as "Extended", where somebody gave it one
	Part                                            []struct {
		ID      json.Number
		Key     string
		Indexes string // "sd" when it has small pictures
		Size    int64
		Stream  []struct {
			ID                                 json.Number
			LanguageCode                       string
			StreamType, Index                  int
			Codec, Key, Decision               string
			BitDepth, DOVIProfile              int
			DisplayTitle, ExtendedDisplayTitle string
			ColorTrc                           string
			Selected                           bool
		}
	}
}

type plexDirectory struct {
	Key, Title, Type string
	Size             int // of a first letter
}

type plexContainer struct {
	TotalSize int
	Directory []plexDirectory
	Metadata  []plexItem
	Hub       []struct {
		Title, Type, HubIdentifier string
		Metadata                   []plexItem
		Directory                  []struct { // people, in a search
			Tag string
			ID  json.Number
		}
	}
	GeneralDecisionCode int
	GeneralDecisionText string
}

// whoAndPlay takes apart what StartPlay made: the device, which stays the same, and this one play on it.
func whoAndPlay(device string) (who, play string) {
	device, _, _ = strings.Cut(device, ".")
	who, play, two := strings.Cut(device, "~")
	if !two {
		return who, who
	}
	return who, play
}

func (p *Plex) Headers(device string) http.Header {
	h := http.Header{}
	who, play := whoAndPlay(device)
	h.Set("X-Plex-Token", p.Token)
	h.Set("X-Plex-Client-Identifier", who)
	h.Set("X-Plex-Session-Identifier", play) // without it Plex loses track of who reads the file, and stops them after five minutes
	h.Set("X-Plex-Product", "Mizly")
	on, name, about := screenName(device)
	h.Set("X-Plex-Device-Name", name)
	h.Set("X-Plex-Device", cmp.Or(about.Get("model"), screens[on], screens["web"]))
	for header, what := range map[string]string{"X-Plex-Version": "version", "X-Plex-Platform-Version": "system", "X-Plex-Model": "model"} {
		if v := about.Get(what); v != "" {
			h.Set(header, v)
		}
	}
	h.Set("X-Plex-Platform", "Chrome") // Plex converts for what this names, and picks the picture on its dashboard by it
	if on == "windows" {
		h.Set("X-Plex-Platform", "Windows")
	}
	return h
}

func (p *Plex) Pass(device string) url.Values {
	q := url.Values{}
	for name, v := range p.Headers(device) {
		q[name] = v
	}
	return q
}

func (p *Plex) get(ctx context.Context, path, device string, q url.Values) (*plexContainer, error) {
	var out struct{ MediaContainer plexContainer }
	err := fetch(ctx, p.client(), "GET", p.URL+path+"?"+q.Encode(), p.Headers(device), nil, &out)
	return &out.MediaContainer, err
}

// asked has what Plex answered lately about a library: its genres, and how many titles each letter has. Every page of a list needs those again.
var asked struct {
	sync.Mutex
	all map[string]plexAnswer
}

type plexAnswer struct {
	*plexContainer
	until time.Time
}

func (p *Plex) lately(ctx context.Context, path string, q url.Values) (*plexContainer, error) {
	key := p.URL + " " + p.Token + " " + path + "?" + q.Encode()
	asked.Lock()
	known, ok := asked.all[key]
	asked.Unlock()
	if ok && time.Now().Before(known.until) {
		return known.plexContainer, nil
	}
	c, err := p.get(ctx, path, "mizly", q)
	if err != nil {
		return c, err
	}
	asked.Lock()
	defer asked.Unlock()
	if asked.all == nil || len(asked.all) > 2000 {
		asked.all = map[string]plexAnswer{}
	}
	asked.all[key] = plexAnswer{c, time.Now().Add(2 * time.Minute)}
	return c, nil
}

func plexCard(m plexItem) Card {
	var c Card
	switch m.Type {
	case "episode":
		c = newCard(m.RatingKey, "episode", m.GrandparentTitle, m.Title, m.GrandparentRatingKey)
		c.Code = episodeCode(m.ParentIndex, m.Index)
	case "season":
		c = newCard(m.ParentRatingKey, "show", m.ParentTitle, m.Title, m.RatingKey)
		c.rated = m.ContentRating
		return c
	default:
		c = newCard(m.RatingKey, m.Type, m.Title, year(m.Year), "")
	}
	c.Percent, c.Library, c.rated = percent(m.ViewOffset, m.Duration), m.LibrarySectionID.String(), m.ContentRating
	c.Seen = m.ViewCount > 0
	if len(m.Media) > 0 {
		c.Sharp, c.Sound = sharp(m.Media[0].Width, m.Media[0].Height), strings.ToUpper(strings.TrimSuffix(m.Media[0].AudioCodec, "-ma"))
		if c.Sound == "DCA" {
			c.Sound = "DTS"
		}
	}
	if m.Type == "show" {
		c.Seen = m.LeafCount > 0 && m.ViewedLeafCount >= m.LeafCount
	}
	for _, g := range append(m.GUIDs, struct{ ID string }{m.GUID}) {
		if id := publicID(g.ID); id != "" {
			c.IDs = append(c.IDs, id)
		}
	}
	return c
}

// publicID reads Plex's way of writing one, today's "tmdb://603" and the older "com.plexapp.agents.themoviedb://603?lang=en".
func publicID(guid string) string {
	from, id, _ := strings.Cut(guid, "://")
	id, _, _ = strings.Cut(id, "?")
	from = strings.TrimPrefix(from, "com.plexapp.agents.")
	if old := map[string]string{"themoviedb": "tmdb", "thetvdb": "tvdb"}[from]; old != "" {
		from = old
	}
	// An older episode has its show's number with a season and an episode behind it, which no other server writes.
	if !slices.Contains([]string{"imdb", "tmdb", "tvdb", "plex"}, from) || id == "" || from != "plex" && strings.Contains(id, "/") {
		return ""
	}
	return from + ":" + id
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
	c, err := p.get(ctx, "/library/sections/all", "mizly", nil)
	if err != nil || len(c.Directory) == 0 { // where it was before Plex documented it
		c, err = p.get(ctx, "/library/sections", "mizly", nil)
	}
	var out []Library
	for _, d := range c.Directory {
		if d.Type == "movie" || d.Type == "show" {
			out = append(out, Library{ID: d.Key, Title: d.Title, Kind: d.Type})
		}
	}
	return out, err
}

func (p *Plex) Rows([]Library) []RowJob {
	return []RowJob{
		func(ctx context.Context) ([]Row, error) { return p.hubs(ctx, "/hubs/continueWatching") },
		func(ctx context.Context) ([]Row, error) {
			rows, err := p.hubs(ctx, "/hubs/promoted")
			if err != nil || len(rows) > 0 {
				return rows, err
			}
			libraries, err := p.Libraries(ctx)
			if err != nil {
				return nil, err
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
	c, err := p.get(ctx, path, "mizly", url.Values{"count": {"20"}})
	if errors.Is(err, statusError(404)) { // older Plex versions
		return nil, nil
	}
	var rows []Row
	for _, h := range c.Hub {
		if path == "/hubs/promoted" && (h.Title == "Continue Watching" || strings.Contains(strings.ToLower(h.HubIdentifier), "continue")) {
			continue // it has a request of its own, and would show twice
		}
		if items := plexCards(h.Metadata); len(items) > 0 {
			rows = append(rows, Row{Title: h.Title, Items: items})
		}
	}
	return rows, err
}

func (p *Plex) section(ctx context.Context, library string, q url.Values, start, size int) (*plexContainer, error) {
	q.Set("includeGuids", "1")
	q.Set("X-Plex-Container-Start", strconv.Itoa(start))
	q.Set("X-Plex-Container-Size", strconv.Itoa(size))
	return p.get(ctx, "/library/sections/"+library+"/all", "mizly", q)
}

func pickKind(kind, movie, other string) string {
	if kind == "movie" {
		return movie
	}
	return other
}

func (p *Plex) recent(ctx context.Context, l Library) ([]Card, error) {
	c, err := p.section(ctx, l.ID, url.Values{"type": {pickKind(l.Kind, "1", "4")}, "sort": {"addedAt:desc"}}, 0, 20)
	return plexCards(c.Metadata), err
}

// look makes the question, or none when nothing can match.
func (p *Plex) look(ctx context.Context, library, kind string, look Look) (url.Values, error) {
	q := url.Values{"type": {pickKind(kind, "1", "2")}, "sort": {map[string]string{"added": "addedAt:desc", "released": "originallyAvailableAt:desc", "rating": "audienceRating:desc"}[look.Sort]}}
	if q.Get("sort") == "" {
		q.Set("sort", "titleSort")
	}
	if look.Unseen {
		q.Set(pickKind(kind, "unwatched", "unwatchedLeaves"), "1")
	}
	if look.Genre != "" { // each server has numbers of its own for them
		all, err := p.genres(ctx, library, kind)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(all, func(g plexDirectory) bool { return strings.EqualFold(g.Title, look.Genre) })
		if at < 0 {
			return nil, nil
		}
		q.Set("genre", all[at].Key)
	}
	return q, nil
}

func (p *Plex) Count(ctx context.Context, library, kind string, look Look) (int, error) {
	q, err := p.look(ctx, library, kind, look)
	if q == nil {
		return 0, err
	}
	c, err := p.section(ctx, library, q, 0, 0)
	return c.TotalSize, err
}

func (p *Plex) Items(ctx context.Context, library, kind string, look Look, start, size int) ([]Card, error) {
	q, err := p.look(ctx, library, kind, look)
	if q == nil {
		return []Card{}, err
	}
	if look.From != "" && look.Sort == "" { // Plex only says how many titles each letter has
		letters := maps.Clone(q)
		letters.Del("sort")
		c, err := p.lately(ctx, "/library/sections/"+library+"/firstCharacter", letters)
		if err != nil {
			return nil, err
		}
		for _, l := range c.Directory {
			if l.Title < look.From {
				start += l.Size
			}
		}
	}
	c, err := p.section(ctx, library, q, start, size)
	out := []Card{}
	for _, m := range c.Metadata {
		for _, card := range plexCards([]plexItem{m}) {
			switch look.Sort {
			case "added":
				card.Order = time.Unix(m.AddedAt, 0).UTC().Format(time.RFC3339)
			case "released":
				card.Order = m.OriginallyAvailableAt
			case "rating":
				card.Order = fmt.Sprintf("%05.2f", m.AudienceRating)
			}
			out = append(out, card)
		}
	}
	return out, err
}

func (p *Plex) genres(ctx context.Context, library, kind string) ([]plexDirectory, error) {
	c, err := p.lately(ctx, "/library/sections/"+library+"/genre", url.Values{"type": {pickKind(kind, "1", "2")}})
	return c.Directory, err
}

func (p *Plex) Genres(ctx context.Context, library, kind string) ([]string, error) {
	all, err := p.genres(ctx, library, kind)
	out := []string{}
	for _, g := range all {
		out = append(out, g.Title)
	}
	return out, err
}

func (p *Plex) Search(ctx context.Context, text string) ([]Card, error) {
	c, err := p.get(ctx, "/hubs/search", "mizly", url.Values{"query": {text}, "limit": {"20"}, "includeGuids": {"1"}})
	var out []Card
	for _, h := range c.Hub {
		if h.Type == "movie" || h.Type == "show" {
			out = append(out, plexCards(h.Metadata)...)
		}
	}
	return out, err
}

func (p *Plex) metadata(ctx context.Context, id string) (plexItem, error) {
	c, err := p.get(ctx, "/library/metadata/"+id, "mizly", url.Values{"includeChapters": {"1"}, "includeMarkers": {"1"}, "includeExtras": {"1"}})
	if err == nil && len(c.Metadata) == 0 {
		err = statusError(404)
	}
	if err != nil {
		return plexItem{}, err
	}
	return c.Metadata[0], nil
}

// asShow is for a title that the page already knows to be a show, so its episodes can be asked for along with the rest.
func asShow(ctx context.Context) context.Context { return context.WithValue(ctx, showKey{}, true) }

type showKey struct{}

func (p *Plex) Item(ctx context.Context, id string) (*Item, error) {
	episodes := sync.OnceValues(func() (*plexContainer, error) { return p.get(ctx, "/library/metadata/"+id+"/allLeaves", "mizly", nil) })
	if ctx.Value(showKey{}) != nil {
		go episodes()
	}
	m, err := p.metadata(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &Item{Card: plexCard(m), Overview: m.Summary, Resume: m.ViewOffset / 1000, Length: m.Duration / 1000, Rated: m.ContentRating, Year: m.Year, Episodes: []Episode{}, Audio: []Track{}, Subs: []Track{}, Chapters: []Chapter{}, Marks: []Mark{}}
	for _, c := range m.Chapter {
		out.Chapters = append(out.Chapters, Chapter{c.Tag, c.StartTimeOffset / 1000})
	}
	for _, k := range m.Marker {
		if k.Type == "intro" || k.Type == "credits" {
			out.Marks = append(out.Marks, Mark{k.Type, k.StartTimeOffset / 1000, k.EndTimeOffset / 1000})
		}
	}
	add := func(name, role, thumb string) {
		one := Someone{Name: name, Role: role}
		if strings.HasPrefix(thumb, "https://") {
			one.Picture = thumb
		}
		out.People = append(out.People, one)
	}
	for _, d := range m.Director {
		out.By = append(out.By, d.Tag)
		add(d.Tag, "Director", d.Thumb)
	}
	for _, w := range m.Writer {
		out.Wrote = append(out.Wrote, w.Tag)
		add(w.Tag, "Writer", w.Thumb)
	}
	for _, r := range m.Role[:min(len(m.Role), 30)] {
		add(r.Tag, r.Role, r.Thumb)
	}
	out.Tagline = m.Tagline
	for _, g := range m.Genre {
		out.Genres = append(out.Genres, g.Tag)
	}
	stars := max(0, m.UserRating) / 2
	out.Rating, out.Scores = &stars, m.scores()
	for _, x := range m.Extras.Metadata {
		if x.Subtype == "trailer" && validID.MatchString(x.RatingKey) {
			out.Trailer = &Trailer{ID: x.RatingKey}
			break
		}
	}
	if m.Type == "show" {
		c, err := episodes()
		if err != nil {
			return nil, err
		}
		for _, e := range c.Metadata {
			out.Episodes = append(out.Episodes, Episode{e.RatingKey, e.ParentIndex, e.Index, e.Title, e.ParentRatingKey, e.ViewCount > 0, percent(e.ViewOffset, e.Duration)})
		}
		return out, nil
	}
	if len(m.Media) > 1 {
		for n, f := range m.Media {
			out.Versions = append(out.Versions, Version{strconv.Itoa(n), f.Title, f.Width, f.Height, f.Bitrate})
		}
		file, _ := ctx.Value(fileKey{}).(string)
		var n int
		if m.Media, n = inFront(m.Media, func(n int, _ plexMedia) bool { return strconv.Itoa(n) == file }); n > 0 {
			out.Version = file
		}
	}
	if len(m.Media) > 0 && len(m.Media[0].Part) > 0 {
		f := m.Media[0]
		out.File = &File{Container: f.Container, Video: f.VideoCodec, Width: f.Width, Height: f.Height, Kbps: f.Bitrate, Size: f.Part[0].Size}
		for _, t := range f.Part[0].Stream {
			if t.StreamType == 1 {
				out.File.Range = map[string]string{"smpte2084": "HDR10", "arib-std-b67": "HLG"}[t.ColorTrc]
				if t.DOVIProfile > 0 {
					out.File.Range = fmt.Sprintf("Dolby Vision %d", t.DOVIProfile)
				}
			}
			track := Track{ID: t.ID.String(), Label: t.ExtendedDisplayTitle, Default: t.Selected, Lang: t.LanguageCode, codec: t.Codec}
			if t.StreamType == 3 {
				track.From = t.Key
				track.Also = slices.Contains(textCodecs, t.Codec) && (t.Key != "" || canExtract)
			}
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
	size, large := strings.CutSuffix(size, "3")
	size, twice := strings.CutSuffix(size, "2")
	width, height, art := 300, 450, "thumb"
	switch size {
	case "wide":
		width, height, art = 1280, 720, "art"
		if twice {
			width, height, twice = 1920, 1080, false
		}
		if large {
			width, height = 2560, 1440
		}
	case "card":
		width, height, art = 480, 270, "art"
	case "still":
		width, height = 480, 270
	case "logo":
		width, height, art = 640, 260, "clearLogo"
	}
	if twice {
		width, height = 2*width, 2*height
	}
	q := url.Values{"width": {strconv.Itoa(width)}, "height": {strconv.Itoa(height)}, "minSize": {"1"}, "upscale": {"1"}, "url": {plexThumb(id, art)}}
	if size == "logo" {
		q.Set("format", "png") // keeps it see-through
		q.Set("minSize", "0")
	}
	return "/photo/:/transcode?" + q.Encode()
}

const plexTranscode = "/video/:/transcode/universal/"

// allows asks Plex whether this viewer may have the file as it is. Newer servers answer 503 for a file nobody asked about first.
// If not, it says why: such as a limit its owner set for people away from home.
func (p *Plex) allows(ctx context.Context, w Want) (ok bool, why, asked string) {
	const any = "container=*&videoCodec=*&audioCodec=*&subtitleCodec=*)"
	q := url.Values{
		"path": {"/library/metadata/" + w.ID}, "mediaIndex": {cmp.Or(w.File, "0")}, "partIndex": {"0"}, "protocol": {"http"}, "directPlay": {"1"}, "directStream": {"0"},
		"X-Plex-Client-Profile-Name": {"Generic"}, // what can be played is already settled, so this takes anything
		"X-Plex-Client-Profile-Extra": {"add-direct-play-profile(type=videoProfile&protocol=http&" + any + "+add-direct-play-profile(type=videoProfile&protocol=mp4&" + any +
			"+add-direct-play-profile(type=subtitleProfile&container=*&subtitleCodec=*)+add-settings(DirectPlayStreamSelection=true)"},
	}
	if w.can("near") { // their own device is in the same home, and asks for itself: limits for people away from home don't count there
		return true, "", plexTranscode + "decision?" + q.Encode()
	}
	answer, err := p.get(ctx, plexTranscode+"decision", w.Device, q)
	if err == nil && answer.GeneralDecisionCode > 1000 { // some versions only take it the other way, for players that decide themselves
		q["hasMDE"], q["subtitles"], q["subtitleStreamID"] = []string{"1"}, []string{"none"}, []string{"0"}
		if again, err := p.get(ctx, plexTranscode+"decision", w.Device, q); err == nil {
			answer = again
		}
	}
	return err != nil || answer.GeneralDecisionCode <= 1000, answer.GeneralDecisionText, plexTranscode + "decision?" + q.Encode() // older servers may not know the question, and give the file anyway
}

func (p *Plex) Play(ctx context.Context, w Want) (*Play, error) {
	m, err := p.metadata(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	var n int
	if m.Media, n = inFront(m.Media, func(n int, _ plexMedia) bool { return strconv.Itoa(n) == w.File }); n == 0 {
		w.File = ""
	}
	if len(m.Media) == 0 || len(m.Media[0].Part) == 0 {
		return nil, userError("The server found nothing playable")
	}
	media, part := m.Media[0], m.Media[0].Part[0]
	small, why, asked := w.Kbps == 0 || media.Bitrate <= w.Kbps, "", ""
	if w.can("everything") && small {
		small, why, asked = p.allows(ctx, w)
	}
	if w.can("everything") && small {
		play, sounds, texts := &Play{Entry: part.Key, How: "original", Pick: &Pick{}, asked: asked, kbps: media.Bitrate}, []sound{}, 0
		for _, t := range part.Stream {
			id := t.ID.String()
			switch {
			case t.StreamType == 1 && t.DOVIProfile == 5 && w.can("no dolby vision"):
				return p.Play(ctx, w.page())
			case t.StreamType == 2:
				sounds = append(sounds, sound{t.Codec, t.LanguageCode, t.ExtendedDisplayTitle})
				if id == w.Audio || w.Audio == "" && t.Selected || play.Pick.Audio == 0 {
					play.Pick.Audio = len(sounds)
				}
			case t.StreamType == 3 && t.Key != "": // a file of its own next to the video
				if id == w.Sub {
					play.Subs = &Subtitles{URL: p.URL + t.Key, Stream: -1, Styled: t.Codec == "ass" || t.Codec == "ssa"}
				}
			case t.StreamType == 3:
				texts++
				if id == w.Sub && w.plain(t.Codec) {
					return p.Play(ctx, w.page())
				} else if id == w.Sub {
					play.Pick.Sub = texts
				}
			}
		}
		if play.Pick.Audio, small = w.hear(sounds, play.Pick.Audio); !small {
			return p.Play(ctx, w.page())
		}
		return play, nil
	}
	playable, firstAudio, audioNow, subNow := media.VideoCodec == "h264" && !strings.Contains(media.VideoProfile, "10"), "", "", ""
	audioCodec, burn := media.AudioCodec, w.Sub != ""
	var subs *Subtitles
	for _, t := range part.Stream {
		id := t.ID.String()
		switch t.StreamType {
		case 1:
			switch deep := t.BitDepth > 8; t.Codec {
			case "h264":
				playable = !deep || w.can("h264-10")
			case "hevc":
				// Dolby Vision profile 5 has no ordinary picture underneath: browsers show it green and purple.
				playable = t.DOVIProfile != 5 && (w.can("hevc-10") || !deep && w.can("hevc"))
			default:
				playable = w.can(t.Codec)
			}
		case 2:
			if firstAudio == "" {
				firstAudio = id
			}
			if t.Selected {
				audioNow = id
			}
			if id == w.Audio {
				audioCodec = t.Codec
			}
		case 3:
			if t.Selected {
				subNow = id
			}
			if id != w.Sub || !w.Draw {
				continue
			}
			switch t.Codec {
			case "srt", "subrip", "ass", "ssa", "vtt", "webvtt":
				burn = false
				subs = &Subtitles{URL: p.URL + part.Key, Stream: t.Index, Styled: t.Codec == "ass" || t.Codec == "ssa"}
				if t.Key != "" { // a file of its own next to the video
					subs.URL, subs.Stream = p.URL+t.Key, -1
				}
			}
		}
	}
	untouched := playable && !burn && small && !w.can("nothing")
	plays := audioCodec == "aac" || audioCodec == "mp3" || w.can(audioCodec)
	first := w.Audio == "" && (audioNow == "" || audioNow == firstAudio) || w.Audio == firstAudio || firstAudio == "" // browsers only play the first
	original := untouched && plays && first && (media.Container == "mp4" || media.Container == "mkv" && w.can("mkv:"+media.VideoCodec))
	if original {
		if untouched, why, asked = p.allows(ctx, w); !untouched {
			original = false
		}
	}
	// Plex has no per-play track choice for these: it remembers the choice on the token owner's account.
	choice := url.Values{}
	if w.Audio != "" && w.Audio != audioNow {
		choice.Set("audioStreamID", w.Audio)
	}
	if burn && w.Sub != subNow {
		choice.Set("subtitleStreamID", w.Sub)
	}
	if len(choice) > 0 {
		if err := fetch(ctx, p.client(), "PUT", p.URL+"/library/parts/"+part.ID.String()+"?"+choice.Encode(), p.Headers(w.Device), nil, nil); err != nil {
			return nil, err
		}
	}
	if original {
		return &Play{Entry: part.Key, How: "original", Subs: subs, asked: asked, kbps: media.Bitrate}, nil
	}
	kbps, size, container, codecs := w.Kbps, "1920x1080", "mpegts", "h264"
	if kbps == 0 {
		kbps = convertKbps
	}
	if kbps < 2500 {
		size = "854x480"
	} else if kbps < 6000 {
		size = "1280x720"
	}
	if untouched {
		size, kbps = "4096x2160", max(200000, media.Bitrate)
		if media.VideoCodec != "h264" {
			container, codecs = "mp4", "h264,"+media.VideoCodec
		}
	}
	extra := "add-transcode-target(type=videoProfile&context=streaming&protocol=hls&container=" + container + "&videoCodec=" + codecs + "&audioCodec=" + w.among("aac,mp3", "ac3", "eac3") + ")"
	if !w.can("h264-10") {
		extra += "+add-limitation(scope=videoCodec&scopeName=h264&type=upperBound&name=video.bitDepth&value=8)"
	}
	_, session := whoAndPlay(w.Device)
	q := url.Values{
		"path": {"/library/metadata/" + w.ID}, "mediaIndex": {cmp.Or(w.File, "0")}, "partIndex": {"0"}, "protocol": {"hls"}, "fastSeek": {"1"},
		"directPlay": {"0"}, "directStream": {"1"}, "directStreamAudio": {"1"}, "subtitles": {"none"},
		"videoBitrate": {strconv.Itoa(kbps)}, "maxVideoBitrate": {strconv.Itoa(kbps)}, "videoQuality": {"99"}, "videoResolution": {size}, "hasMDE": {"1"}, "transcodeSessionId": {session}, "session": {session}, // the names before and after Plex documented them
		"X-Plex-Client-Profile-Extra": {extra},
	}
	if burn {
		q.Set("subtitles", "burn")
	}
	decision, err := p.get(ctx, plexTranscode+"decision", w.Device, q)
	if err != nil {
		return nil, err
	}
	if decision.GeneralDecisionCode >= 2000 {
		return nil, userError("Plex refused to play this: " + decision.GeneralDecisionText)
	}
	how := "convert"
	if untouched {
		how = "copy"
	}
	for _, m := range decision.Metadata { // Plex has the last word
		for _, media := range m.Media {
			for _, part := range media.Part {
				for _, t := range part.Stream {
					if t.StreamType == 1 && t.Decision == "transcode" {
						how = "convert"
					}
				}
			}
		}
	}
	play := &Play{Entry: plexTranscode + "start.m3u8?" + q.Encode(), Prefix: plexTranscode + "session/" + session + "/", Session: session, HLS: true, How: how, Subs: subs, Why: why, kbps: media.Bitrate}
	if !playable {
		play.Cant = media.VideoCodec
	}
	return play, nil
}

// ownWords is what the viewer's own device tells Plex while it plays: Plex goes by who tells it to know whether someone is at home.
func (p *Play) ownWords() object {
	if p.on.Conn().Type != "plex" {
		return nil
	}
	sign := func(path string) string { return (&Play{on: p.on, Device: p.Device, Entry: path}).signed() }
	out := object{"timeline": sign("/:/timeline?" + url.Values{"ratingKey": {p.item}, "key": {"/library/metadata/" + p.item}}.Encode())}
	if p.asked != "" {
		out["ask"] = sign(p.asked)
	}
	if p.Session != "" {
		out["ping"], out["stop"] = sign(plexTranscode+"ping?session="+p.Session), sign(plexTranscode+"stop?session="+p.Session)
	}
	return out
}

func (p *Plex) tell(ctx context.Context, what string, play *Play) error {
	if play.Session == "" {
		return nil
	}
	return fetch(ctx, p.client(), "GET", p.URL+plexTranscode+what+"?session="+play.Session, p.Headers(play.Device), nil, nil)
}
func (p *Plex) Ping(ctx context.Context, play *Play) error { return p.tell(ctx, "ping", play) }
func (p *Plex) Stop(ctx context.Context, play *Play) error { return p.tell(ctx, "stop", play) }

func (p *Plex) Remember(ctx context.Context, play *Play, at Place, state string) error {
	now := "playing"
	if state == "stop" {
		now = "stopped"
	} else if at.Paused {
		now = "paused"
	}
	ms := func(s float64) string { return strconv.Itoa(int(s * 1000)) }
	q := url.Values{"ratingKey": {play.item}, "key": {"/library/metadata/" + play.item}, "state": {now}, "time": {ms(at.At)}, "duration": {ms(at.Length)}}
	where := p.URL + "/:/timeline?" + q.Encode()
	if err := fetch(ctx, p.client(), "POST", where, p.Headers(play.Device), nil, nil); err == nil || ctx.Err() != nil {
		return err
	}
	return fetch(ctx, p.client(), "GET", where, p.Headers(play.Device), nil, nil) // older servers
}

func (p *Plex) Mark(ctx context.Context, id, what string, stars float64) error {
	if what == "save" || what == "unsave" {
		return p.save(ctx, id, what == "save")
	}
	method, path, q := "GET", "/:/scrobble", url.Values{"key": {id}, "identifier": {"com.plexapp.plugins.library"}}
	switch what {
	case "unwatched":
		path = "/:/unscrobble"
	case "forget":
		method, path, q = "PUT", "/actions/removeFromContinueWatching", url.Values{"ratingKey": {id}}
	case "rate":
		method, path = "PUT", "/:/rate"
		q.Set("rating", "-1") // none
		if stars > 0 {
			q.Set("rating", strconv.FormatFloat(stars*2, 'f', -1, 64))
		}
	}
	return fetch(ctx, p.client(), method, p.URL+path+"?"+q.Encode(), p.Headers("mizly"), nil, nil)
}

func (p *Plex) Playing(ctx context.Context) ([]Watching, error) {
	c, err := p.get(ctx, "/status/sessions", "mizly", nil)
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
	Genres, Taglines               []string
	ID                             string `json:"Id"`
	Type, Name, SeriesName         string
	SeriesID                       string `json:"SeriesId"`
	Overview                       string
	ProductionYear                 int
	DateCreated, PremiereDate      string
	CommunityRating, CriticRating  float64
	LocalTrailerCount              int
	RemoteTrailers                 []struct{ URL string }
	ParentIndexNumber, IndexNumber *int
	Width, Height                  int
	RunTimeTicks                   float64
	MediaSources                   []embySource
	SeasonID                       string `json:"SeasonId"`
	UserData                       struct {
		PlayedPercentage, PlaybackPositionTicks float64
		Played                                  bool
	}
	ProviderIDs map[string]string `json:"ProviderIds"`
	People      []struct {
		ID                                string `json:"Id"`
		Name, Role, Type, PrimaryImageTag string
	}
	Chapters []struct {
		Name, MarkerType   string
		StartPositionTicks float64
	}
}

type embySource struct {
	MediaAttachments []struct {
		DeliveryURL string `json:"DeliveryUrl"`
	}
	ID                                                  string `json:"Id"`
	Name                                                string
	Container                                           string
	Size                                                int64
	Bitrate                                             int
	SupportsDirectPlay                                  bool
	TranscodingURL                                      string `json:"TranscodingUrl"`
	DefaultAudioStreamIndex, DefaultSubtitleStreamIndex *int
	MediaStreams                                        []struct {
		Type, DisplayTitle, Language string
		Codec, DeliveryMethod        string
		DeliveryURL                  string `json:"DeliveryUrl"`
		VideoRangeType               string
		Index, Width, Height         int
		IsExternal                   bool
	}
}

type object = map[string]any

// pick is the soundtrack and subtitles for an app's own player, or nil if it can't play this file.
func (s embySource) pick(w Want) *Pick {
	out, sounds, texts := &Pick{}, []sound{}, 0
	for _, t := range s.MediaStreams {
		index := strconv.Itoa(t.Index)
		switch {
		case t.IsExternal:
		case t.Type == "Video" && t.VideoRangeType == "DOVI" && w.can("no dolby vision"):
			return nil
		case t.Type == "Audio":
			sounds = append(sounds, sound{t.Codec, t.Language, t.DisplayTitle})
			if index == w.Audio || out.Audio == 0 || w.Audio == "" && s.DefaultAudioStreamIndex != nil && *s.DefaultAudioStreamIndex == t.Index {
				out.Audio = len(sounds)
			}
		case t.Type == "Subtitle":
			texts++
			if index == w.Sub {
				out.Sub = texts
			}
		}
	}
	var ok bool
	if out.Audio, ok = w.hear(sounds, out.Audio); !ok {
		return nil
	}
	return out
}

// browserProfile tells the server what this browser plays, so it converts as little as it can.
func (e *EmbyFamily) browserProfile(w Want) object {
	video, audio := w.among("h264", "hevc", "av1", "vp9"), w.among("aac,mp3", "ac3", "eac3", "opus", "flac")
	direct := []object{{"Type": "Video", "Container": "mp4,m4v", "VideoCodec": video, "AudioCodec": audio}}
	var mkv []string
	for _, codec := range strings.Split(video, ",") {
		if w.can("mkv:" + codec) {
			mkv = append(mkv, codec)
		}
	}
	if len(mkv) > 0 {
		direct = append(direct, object{"Type": "Video", "Container": "mkv", "VideoCodec": strings.Join(mkv, ","), "AudioCodec": audio})
	}
	if w.can("nothing") {
		direct = []object{}
	}
	hls := object{"Type": "Video", "Container": "ts", "Protocol": "hls", "Context": "Streaming", "VideoCodec": "h264", "AudioCodec": w.among("aac,mp3", "ac3", "eac3"),
		"MaxAudioChannels": "6", "MinSegments": 1, "SegmentLength": 3, "BreakOnNonKeyFrames": false}
	if video != "h264" && e.Type != "emby" { // the newer formats need MP4 pieces, which Emby doesn't make
		hls["Container"], hls["VideoCodec"] = "mp4", video
	}
	limit := func(property, most string) object {
		return object{"Condition": "LessThanEqual", "Property": property, "Value": most, "IsRequired": false}
	}
	depth := func(deep string) string {
		if w.can(deep) {
			return "10"
		}
		return "8"
	}
	hevc := []object{limit("VideoBitDepth", depth("hevc-10")), {"Condition": "NotEquals", "Property": "VideoRangeType", "Value": "DOVI", "IsRequired": false}}
	text := "Encode"
	if w.Draw {
		text = "External"
	}
	subs := []object{}
	for _, f := range []string{"ass", "ssa", "srt", "subrip", "vtt", "webvtt"} {
		subs = append(subs, object{"Format": f, "Method": text})
	}
	for _, f := range []string{"mov_text", "pgssub", "pgs", "dvdsub", "dvbsub"} {
		subs = append(subs, object{"Format": f, "Method": "Encode"})
	}
	return object{
		"MaxStreamingBitrate": e.bitrate(w), "DirectPlayProfiles": direct, "TranscodingProfiles": []object{hls},
		"CodecProfiles": []object{
			{"Type": "Video", "Codec": "h264", "Conditions": []object{limit("VideoBitDepth", depth("h264-10")), limit("Width", "1920"), limit("VideoBitrate", "40000000")}},
			// Plain Dolby Vision has no ordinary picture underneath: browsers show it green and purple.
			{"Type": "Video", "Codec": "hevc", "Conditions": hevc},
			{"Type": "VideoAudio", "Conditions": []object{{"Condition": "Equals", "Property": "IsSecondaryAudio", "Value": "false", "IsRequired": false}}}},
		"SubtitleProfiles": subs, "ContainerProfiles": []object{},
	}
}

func (e *EmbyFamily) bitrate(w Want) int {
	if w.Kbps == 0 {
		return 200_000_000
	}
	return w.Kbps * 1000
}

func (e *EmbyFamily) Headers(device string) http.Header {
	_, name, about := screenName(device)
	id, _ := whoAndPlay(device)
	who := fmt.Sprintf(`MediaBrowser Client="Mizly", Device="%s", DeviceId="%s", Version="%s"`, name, id, cmp.Or(about.Get("version"), "3.0"))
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

func (e *EmbyFamily) Pass(device string) url.Values {
	id, _ := whoAndPlay(device)
	q := url.Values{"api_key": {e.Token}, "DeviceId": {id}}
	if e.Type != "emby" { // Jellyfin is dropping the older name
		q.Set("ApiKey", e.Token)
	}
	return q
}

func (e *EmbyFamily) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("userId", e.UserID)
	if q.Get("Limit") != "" && q.Get("EnableTotalRecordCount") == "" { // counting all there are takes longer than finding the few that are asked for
		q.Set("EnableTotalRecordCount", "false")
	}
	return fetch(ctx, e.client(), "GET", e.URL+path+"?"+q.Encode(), e.Headers("mizly"), nil, out)
}

func embyCard(i embyItem) Card {
	c := newCard(i.ID, "movie", i.Name, year(i.ProductionYear), "")
	switch i.Type {
	case "Episode":
		c = newCard(i.ID, "episode", i.SeriesName, i.Name, i.SeriesID)
		c.Code = episodeCode(i.ParentIndexNumber, i.IndexNumber)
	}
	for from, id := range i.ProviderIDs {
		if from = strings.ToLower(from); id != "" && (from == "tmdb" || from == "imdb" || from == "tvdb") {
			c.IDs = append(c.IDs, from+":"+id)
		}
	}
	slices.Sort(c.IDs)
	c.Seen, c.rated = i.UserData.Played, i.OfficialRating
	if i.Type == "Series" {
		c.Kind = "show"
		return c // its percentage counts watched episodes, not a place to resume
	}
	c.Percent, c.Sharp = percent(i.UserData.PlayedPercentage, 100), sharp(i.Width, i.Height)
	return c
}

// sharp names a picture's size. A wide film has few lines, and an old show is narrow, so either will do.
func sharp(w, h int) string {
	switch {
	case w > 2600 || h > 1500:
		return "4K"
	case w > 1500 || h > 900:
		return "1080p"
	case w > 1100 || h > 650:
		return "720p"
	case w > 0:
		return "SD"
	}
	return ""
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
	q.Set("Fields", "ProviderIds,OfficialRating,Width,Height") // only Emby has to be asked for the second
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
		err := e.get(ctx, e.own("/Items/Resume", "/UserItems/Resume"), url.Values{"MediaTypes": {"Video"}, "Limit": {"20"}, "Fields": {"ProviderIds,OfficialRating,Width,Height"}}, &page)
		return []Row{{Title: "Continue Watching", Items: embyCards(page.Items)}}, err
	}
	return append([]RowJob{resume}, recentRows(libraries, func(ctx context.Context, l Library) ([]Card, error) {
		return e.list(ctx, url.Values{"ParentId": {l.ID}, "IncludeItemTypes": {pickKind(l.Kind, "Movie", "Episode")},
			"SortBy": {"DateCreated"}, "SortOrder": {"Descending"}, "Limit": {"20"}})
	})...)
}

func (e *EmbyFamily) look(library, kind string, look Look, start, size int) url.Values {
	q := url.Values{"ParentId": {library}, "IncludeItemTypes": {pickKind(kind, "Movie", "Series")}, "Recursive": {"true"}, "Fields": {"ProviderIds,DateCreated,Width,Height"},
		"SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "StartIndex": {strconv.Itoa(start)}, "Limit": {strconv.Itoa(size)}}
	if by := map[string]string{"added": "DateCreated", "released": "PremiereDate", "rating": "CommunityRating"}[look.Sort]; by != "" {
		q.Set("SortBy", by+",SortName")
		q.Set("SortOrder", "Descending")
	}
	if e.Type == "emby" { // the others always send these
		q.Set("Fields", "ProviderIds,DateCreated,PremiereDate,CommunityRating,ProductionYear,OfficialRating,Width,Height")
	}
	if look.Unseen {
		q.Set("Filters", "IsUnplayed")
	}
	if look.Genre != "" {
		q.Set("Genres", look.Genre)
	}
	if look.From != "" && look.Sort == "" {
		q.Set("NameStartsWithOrGreater", look.From)
	}
	return q
}

func (e *EmbyFamily) Count(ctx context.Context, library, kind string, look Look) (int, error) {
	var page struct{ TotalRecordCount int }
	q := e.look(library, kind, look, 0, 1)
	q.Set("EnableTotalRecordCount", "true")
	err := e.get(ctx, "/Items", q, &page) // before the number is read from it
	return page.TotalRecordCount, err
}

func (e *EmbyFamily) Items(ctx context.Context, library, kind string, look Look, start, size int) ([]Card, error) {
	var page struct{ Items []embyItem }
	err := e.get(ctx, "/Items", e.look(library, kind, look, start, size), &page)
	out := embyCards(page.Items)
	for n, i := range page.Items {
		switch look.Sort {
		case "added":
			out[n].Order = i.DateCreated
		case "released":
			out[n].Order, _, _ = strings.Cut(i.PremiereDate, "T")
		case "rating":
			out[n].Order = fmt.Sprintf("%05.2f", i.CommunityRating)
		}
	}
	return out, err
}

func (e *EmbyFamily) Genres(ctx context.Context, library, kind string) ([]string, error) {
	var page struct{ Items []struct{ Name string } }
	err := e.get(ctx, "/Genres", url.Values{"ParentId": {library}, "IncludeItemTypes": {pickKind(kind, "Movie", "Series")}, "Recursive": {"true"}}, &page)
	out := []string{}
	for _, g := range page.Items {
		out = append(out, g.Name)
	}
	return out, err
}

func (e *EmbyFamily) Search(ctx context.Context, text string) ([]Card, error) {
	return e.list(ctx, url.Values{"SearchTerm": {text}, "IncludeItemTypes": {"Movie,Series"}, "Limit": {"20"}})
}

func (e *EmbyFamily) Item(ctx context.Context, id string) (*Item, error) {
	// Together with the film, because a server far away takes its time for each question.
	parts := sync.OnceValue(func() []Mark { return e.parts(ctx, id) })
	show := sync.OnceValues(func() (struct{ Items []embyItem }, error) {
		var page struct{ Items []embyItem }
		err := e.get(ctx, "/Shows/"+id+"/Episodes", url.Values{}, &page)
		return page, err
	})
	if ctx.Value(showKey{}) != nil {
		go show()
	} else if e.Type == "jellyfin" {
		go parts()
	}
	var page struct{ Items []embyItem }
	if err := e.get(ctx, "/Items", url.Values{"Ids": {id}, "Fields": {"Overview,MediaSources,MediaStreams,Chapters,ProviderIds,People,Genres,Taglines,RemoteTrailers,LocalTrailerCount,OfficialRating,CommunityRating,CriticRating"}}, &page); err != nil {
		return nil, err
	}
	if len(page.Items) == 0 {
		return nil, statusError(404)
	}
	i := page.Items[0]
	out := &Item{Card: embyCard(i), Overview: i.Overview, Resume: i.UserData.PlaybackPositionTicks / 1e7, Length: i.RunTimeTicks / 1e7, Rated: i.OfficialRating, Year: i.ProductionYear, Episodes: []Episode{}, Audio: []Track{}, Subs: []Track{}, Chapters: []Chapter{}, Marks: []Mark{}}
	for _, p := range i.People[:min(len(i.People), 30)] {
		one := Someone{Name: p.Name, Role: cmp.Or(p.Role, p.Type)}
		if p.PrimaryImageTag != "" && validID.MatchString(p.ID) {
			one.ID = p.ID
		}
		out.People = append(out.People, one)
	}
	for _, p := range i.People {
		switch p.Type {
		case "Director":
			out.By = append(out.By, p.Name)
		case "Writer":
			out.Wrote = append(out.Wrote, p.Name)
		}
	}
	if out.Genres = i.Genres; len(i.Taglines) > 0 {
		out.Tagline = i.Taglines[0]
	}
	if i.CommunityRating > 0 {
		out.Scores = append(out.Scores, Score{"Viewers", outOfTen(i.CommunityRating)})
	}
	if i.CriticRating > 0 {
		out.Scores = append(out.Scores, Score{"Critics", fmt.Sprintf("%.0f%%", i.CriticRating)})
	}
	var wait sync.WaitGroup // all at once, because each is a question of its own
	wait.Go(func() { out.Trailer = e.trailer(ctx, i) })
	wait.Go(func() { e.chapters(out, i, parts) })
	defer wait.Wait()
	if out.Kind == "show" {
		all, err := show()
		if err != nil {
			return nil, err
		}
		for _, x := range all.Items {
			out.Episodes = append(out.Episodes, Episode{x.ID, x.ParentIndexNumber, x.IndexNumber, x.Name, x.SeasonID, x.UserData.Played, percent(x.UserData.PlayedPercentage, 100)})
		}
		return out, nil
	}
	if len(i.MediaSources) > 1 {
		for _, s := range i.MediaSources {
			v := Version{ID: s.ID, Name: s.Name, Kbps: s.Bitrate / 1000}
			for _, t := range s.MediaStreams {
				if t.Type == "Video" && v.Width == 0 {
					v.Width, v.Height = t.Width, t.Height
				}
			}
			out.Versions = append(out.Versions, v)
		}
		file, _ := ctx.Value(fileKey{}).(string)
		var n int
		if i.MediaSources, n = inFront(i.MediaSources, func(_ int, s embySource) bool { return s.ID == file }); n > 0 {
			out.Version = file
		}
	}
	if len(i.MediaSources) > 0 {
		source := i.MediaSources[0]
		is := func(d *int, n int) bool { return d != nil && *d == n }
		for _, t := range source.MediaStreams {
			track := Track{ID: strconv.Itoa(t.Index), Label: plainLabel(t.DisplayTitle), Lang: t.Language, codec: t.Codec, Also: t.Type == "Subtitle" && slices.Contains(textCodecs, t.Codec)}
			if t.Type == "Subtitle" && t.IsExternal {
				track.From = fmt.Sprintf("/Videos/%s/%s/Subtitles/%d/0/Stream.%s", id, source.ID, t.Index, map[string]string{"ass": "ass", "ssa": "ass", "vtt": "vtt", "webvtt": "vtt"}[t.Codec])
				if strings.HasSuffix(track.From, ".") {
					track.From += "srt"
				}
			}
			if track.Label == "" {
				track.Label = t.Language
			}
			if track.Label == "" {
				track.Label = "Track " + track.ID
			}
			switch t.Type {
			case "Video":
				if out.File == nil {
					out.File = &File{Container: source.Container, Video: t.Codec, Width: t.Width, Height: t.Height, Kbps: source.Bitrate / 1000, Size: source.Size}
					if out.File.Range = t.VideoRangeType; strings.HasPrefix(t.VideoRangeType, "DOVI") {
						out.File.Range = "Dolby Vision"
					} else if t.VideoRangeType == "SDR" {
						out.File.Range = ""
					}
				}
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

// trailer is the one that lies next to the film, or else one that the film databases name.
func (e *EmbyFamily) trailer(ctx context.Context, i embyItem) *Trailer {
	if i.LocalTrailerCount > 0 {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var all []struct {
			ID string `json:"Id"`
		}
		if err := e.get(ctx, e.own("/Items/", "/Items/")+i.ID+"/LocalTrailers", url.Values{}, &all); err == nil && len(all) > 0 && validID.MatchString(all[0].ID) {
			return &Trailer{ID: all[0].ID}
		}
	}
	for _, t := range i.RemoteTrailers {
		if one := onYouTube(t.URL); one != nil {
			return one
		}
	}
	return nil
}

// chapters fills in the chapters and the parts to skip. Emby mixes the two; Jellyfin 10.10 and newer keeps the parts apart.
func (e *EmbyFamily) chapters(out *Item, i embyItem, parts func() []Mark) {
	from := -1.
	for _, c := range i.Chapters {
		at := c.StartPositionTicks / 1e7
		switch c.MarkerType {
		case "IntroStart":
			from = at
		case "IntroEnd":
			if from >= 0 {
				out.Marks = append(out.Marks, Mark{"intro", from, at})
			}
		case "CreditsStart":
			out.Marks = append(out.Marks, Mark{"credits", at, out.Length})
		default:
			out.Chapters = append(out.Chapters, Chapter{c.Name, at})
		}
	}
	if e.Type == "jellyfin" && out.Kind != "show" {
		out.Marks = append(out.Marks, parts()...)
	}
}

func (e *EmbyFamily) parts(ctx context.Context, id string) (out []Mark) {
	var parts struct {
		Items []struct {
			Type                 string
			StartTicks, EndTicks float64
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if e.get(ctx, "/MediaSegments/"+id, url.Values{}, &parts) != nil {
		return // older servers don't have them
	}
	for _, p := range parts.Items {
		if kind := map[string]string{"Recap": "recap", "Intro": "intro", "Outro": "credits"}[p.Type]; kind != "" {
			out = append(out, Mark{kind, p.StartTicks / 1e7, p.EndTicks / 1e7})
		}
	}
	return
}

func (e *EmbyFamily) Picture(id, size string) string {
	path := "/Items/" + id + "/Images/"
	switch size {
	case "2":
		return path + "Primary?maxWidth=600&quality=90"
	case "wide3":
		return path + "Backdrop?maxWidth=2560&quality=90"
	case "wide2":
		return path + "Backdrop?maxWidth=1920&quality=90"
	case "card2":
		return path + "Backdrop?maxWidth=960&quality=90"
	case "still2":
		return path + "Primary?maxWidth=960&quality=80"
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

func (e *EmbyFamily) Play(ctx context.Context, w Want) (*Play, error) {
	profile := e.browserProfile(w)
	if w.can("everything") {
		profile["DirectPlayProfiles"], profile["CodecProfiles"] = []object{{"Type": "Video"}}, []object{}
		subs := []object{}
		for _, how := range []string{"Embed", "External"} {
			for _, f := range []string{"ass", "ssa", "srt", "subrip", "vtt", "webvtt", "mov_text", "pgssub", "pgs", "dvdsub", "dvbsub"} {
				subs = append(subs, object{"Format": f, "Method": how})
			}
		}
		profile["SubtitleProfiles"] = subs
	}
	body := object{"UserId": e.UserID, "DeviceProfile": profile, "MaxStreamingBitrate": e.bitrate(w), "AutoOpenLiveStream": true, "SubtitleStreamIndex": -1}
	if w.File != "" {
		body["MediaSourceId"] = w.File
	}
	sub := -1
	for name, value := range map[string]string{"AudioStreamIndex": w.Audio, "SubtitleStreamIndex": w.Sub} {
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, userError("Unknown track")
		}
		body[name] = n
		if name == "SubtitleStreamIndex" {
			sub = n
		}
	}
	var info struct {
		PlaySessionID string `json:"PlaySessionId"`
		ErrorCode     string
		MediaSources  []embySource
	}
	if err := fetch(ctx, e.client(), "POST", e.URL+"/Items/"+w.ID+"/PlaybackInfo", e.Headers(w.Device), body, &info); err != nil {
		return nil, err
	}
	if len(info.MediaSources) == 0 {
		return nil, userError("The server found nothing playable")
	}
	info.MediaSources, _ = inFront(info.MediaSources, func(_ int, s embySource) bool { return s.ID == w.File })
	source := info.MediaSources[0]
	play := &Play{Session: info.PlaySessionID, kbps: source.Bitrate / 1000}
	for _, t := range source.MediaStreams {
		if w.can("everything") && t.Type == "Subtitle" && t.Index == sub && !t.IsExternal && w.plain(t.Codec) {
			return e.Play(ctx, w.page())
		}
		if w.Draw && t.Type == "Subtitle" && t.Index == sub && t.DeliveryMethod == "External" && strings.HasPrefix(t.DeliveryURL, "/") {
			play.Subs = &Subtitles{URL: e.URL + t.DeliveryURL, Stream: -1, Styled: t.Codec == "ass" || t.Codec == "ssa"}
			for _, a := range source.MediaAttachments {
				if strings.HasPrefix(a.DeliveryURL, "/") {
					play.Subs.Fonts = append(play.Subs.Fonts, e.URL+a.DeliveryURL)
				}
			}
		}
	}
	if source.SupportsDirectPlay {
		q := url.Values{"static": {"true"}, "mediaSourceId": {source.ID}, "playSessionId": {info.PlaySessionID}}
		play.Entry, play.How = "/Videos/"+w.ID+"/stream?"+q.Encode(), "original"
		if w.can("everything") {
			if play.Pick = source.pick(w); play.Pick == nil {
				return e.Play(ctx, w.page())
			}
			if play.Pick.Sub > 0 {
				play.Subs = nil // it's inside, with its own fonts
			}
			return play, nil
		}
		return play, nil
	}
	// Jellyfin writes the id with dashes here, so the allowed folder comes from its own address: /videos/<id>/
	folder := strings.SplitN(source.TranscodingURL, "/", 4)
	if len(folder) < 4 || folder[0] != "" {
		return nil, userError("The server can't convert this file for a browser")
	}
	play.Entry, play.Prefix, play.HLS, play.How = source.TranscodingURL, "/"+folder[1]+"/"+folder[2]+"/", true, "copy"
	if at, err := url.Parse(source.TranscodingURL); err == nil {
		for _, why := range strings.Split(at.Query().Get("TranscodeReasons"), ",") {
			if strings.HasPrefix(why, "Video") || strings.HasPrefix(why, "Subtitle") || why == "ContainerBitrateExceedsLimit" {
				play.How = "convert"
			}
			if strings.HasPrefix(why, "Video") && why != "VideoBitrateNotSupported" {
				for _, t := range source.MediaStreams {
					if t.Type == "Video" {
						play.Cant = strings.ToLower(t.Codec)
					}
				}
			}
		}
	}
	return play, nil
}

// These servers restart a conversion themselves when the player asks for the next piece.
func (e *EmbyFamily) Remember(ctx context.Context, play *Play, at Place, state string) error {
	path := map[string]string{"progress": "/Progress", "stop": "/Stopped"}[state]
	body := object{"ItemId": play.item, "PlaySessionId": play.Session, "PositionTicks": int64(at.At * 1e7), "IsPaused": at.Paused, "CanSeek": true}
	return fetch(ctx, e.client(), "POST", e.URL+"/Sessions/Playing"+path, e.Headers(play.Device), body, nil)
}

func (e *EmbyFamily) Ping(context.Context, *Play) error { return nil }

func (e *EmbyFamily) Stop(ctx context.Context, play *Play) error {
	id, _ := whoAndPlay(play.Device)
	q := url.Values{"deviceId": {id}, "playSessionId": {play.Session}}
	return fetch(ctx, e.client(), "DELETE", e.URL+"/Videos/ActiveEncodings?"+q.Encode(), e.Headers(play.Device), nil, nil)
}

func (e *EmbyFamily) Mark(ctx context.Context, id, what string, _ float64) error {
	method, path, body := "POST", e.own("/PlayedItems/", "/UserPlayedItems/")+id+"?", any(nil)
	switch what {
	case "unwatched":
		method = "DELETE"
	case "forget": // only Emby can hide a title and keep the place. The others show it for as long as there is one
		if path = e.own("/Items/", "/UserItems/") + id; e.Type == "emby" {
			path += "/HideFromResume?Hide=true&"
		} else {
			path, body = path+"/UserData?", object{"PlaybackPositionTicks": 0}
		}
	case "save", "unsave":
		if path = e.own("/FavoriteItems/", "/UserFavoriteItems/") + id + "?"; what == "unsave" {
			method = "DELETE"
		}
	case "rate":
		return userError("This server has no ratings")
	}
	return fetch(ctx, e.client(), method, e.URL+path+url.Values{"userId": {e.UserID}}.Encode(), e.Headers("mizly"), body, nil)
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

// leftover is the name that a program gave a track when it wrote the file.
var leftover = regexp.MustCompile(`(?i)^(isomedia file|(sound|video|subtitle) ?handler|gpac (iso|mpeg)|core media (audio|video)|mainconcept|apple (sound|video) media handler|l-smash)`)

// plainLabel leaves that name out. Jellyfin and Emby put it in front: "IsoMedia File Produced by Google - AAC - Stereo".
func plainLabel(label string) string {
	if name, rest, more := strings.Cut(label, " - "); more && leftover.MatchString(name) {
		return rest
	}
	return label
}
