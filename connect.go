package main

// Adding a media server from the Account page.

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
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

// Variables only so that tests can stand in for Plex's website.
var plexTV, plexClients = "https://plex.tv", "https://clients.plex.tv"

// How long to wait for a server that doesn't answer.
var answerTime = 10 * time.Second

// first makes every try at once, the best one first in the list, and gives the best that worked. After one works it only
// waits a little longer for a better one, so nobody waits for an address that will never answer.
func first(n int, longer func(i int) time.Duration, try func(i int) error) (best int, errs []error) {
	type result struct {
		at  int
		err error
	}
	done := make(chan result, n)
	for i := range n {
		go func() { done <- result{i, try(i)} }()
	}
	best, errs = -1, make([]error, n)
	var enough <-chan time.Time
	for left := n; left > 0 && best != 0; {
		select {
		case <-enough:
			return best, errs
		case r := <-done:
			left--
			errs[r.at] = r.err
			if r.err == nil && (best < 0 || r.at < best) {
				best, enough = r.at, time.After(longer(r.at))
			}
		}
	}
	return best, errs
}

var errOther = errors.New("another server answered")

type plexPin struct {
	user, client, code, token string
	id                        int
	made                      time.Time
	found                     map[string]func() (string, error) // the address of each server, looked for since the list was shown
}

func (u *User) trusts(address string) bool {
	return u.Role == "owner" || slices.Contains(u.OwnerURLs, address)
}

func (a *App) save(ctx context.Context, u *User, c Connection, account string, ways ...string) (any, error) {
	add := object{"type": c.Type, "name": short(c.Name, 60), "url": c.URL, "token": c.Token, "userId": c.UserID, "account": account, "home": c.Home, "machine": c.Machine, "ways": ways}
	var out struct{ Error string }
	err := a.ask(ctx, "POST", "connections?user="+url.QueryEscape(u.ID), "", object{"add": add}, &out)
	if err == nil && out.Error != "" {
		err = userError(out.Error)
	}
	if u.Role == "owner" { // others may use the owner's addresses
		a.visitors.forget("")
	} else {
		a.visitors.forget(u.ID)
	}
	return object{"name": c.Name}, err
}

func (a *App) connect(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Type, Address, Username, Password, Key string
		Home                                   string // the id of the server the app found at this address
		Servers                                []string
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	switch d.Type {
	case "plex":
		return a.addPlex(r.Context(), u, d.Key, d.Servers)
	case "jellyfin", "emby", "silo":
		return a.addEmbyFamily(r.Context(), u, d.Type, d.Address, d.Username, d.Password, d.Home)
	}
	return nil, userError("Unknown kind of server")
}

// ---------- Jellyfin, Emby and Silo: an address and a normal sign-in

// addresses turns what someone typed into what to try, secure first.
func addresses(typed string) ([]string, error) {
	typed = strings.TrimSpace(typed)
	tries := []string{typed}
	if !strings.Contains(typed, "://") {
		tries = []string{"https://" + typed, "http://" + typed}
	}
	for i, t := range tries {
		p, err := url.Parse(t)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Hostname() == "" || p.User != nil {
			return nil, userError("Enter an address like 192.168.1.20:8096 or https://media.example.com")
		}
		// People often paste the address of the page they were on.
		path := strings.TrimRight(p.Path, "/")
		if at := strings.Index(path+"/", "/web/"); at >= 0 {
			path = path[:at]
		}
		tries[i] = p.Scheme + "://" + strings.ToLower(p.Host) + path
	}
	return tries, nil
}

// openly refuses to send a password over the internet where anyone on the way can read it, unless they typed http themselves.
// Otherwise whoever blocks https on a network would get it that way.
func openly(tries []string, best int) error {
	p, err := url.Parse(tries[best])
	if err != nil || len(tries) == 1 || p.Scheme == "https" || homeName.MatchString(p.Hostname()) {
		return err
	}
	if ip, err := netip.ParseAddr(p.Hostname()); err == nil && !publicAddress(ip.Unmap()) {
		return nil
	}
	return userError("This server only answers without https, so others could read your password on the way. If that's fine, type http:// in front of the address")
}

var homeName = regexp.MustCompile(`(?i)^[^.:]+$|\.(local|lan|home|internal)$`)

// near keeps the servers that Mizly can use, of those an app says it heard on its own network: the ones Mizly reaches by itself,
// and those that the app will have to fetch from.
func (a *App) near(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	type server struct {
		Type    string `json:"type"`
		Address string `json:"address"`
		Name    string `json:"name"`
		ID      string `json:"id"`
		id      string
	}
	var d struct{ Found []server }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	d.Found = d.Found[:min(len(d.Found), 24)]
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var wait sync.WaitGroup
	for i := range d.Found {
		s := &d.Found[i]
		tries, err := addresses(s.Address)
		if err != nil || len(tries) != 1 || !slices.Contains([]string{"emby", "jellyfin", "silo"}, s.Type) {
			continue
		}
		s.Address = tries[0]
		wait.Go(func() {
			var info struct{ ServerName, Version, ID string }
			c := Connection{URL: s.Address, Trusted: u.trusts(s.Address)}
			if fetch(ctx, c.client(), "GET", c.URL+"/System/Info/Public", nil, nil, &info) == nil && info.Version != "" {
				s.Name, s.id = cmp.Or(short(info.ServerName, 60), "Media server"), cmp.Or(info.ID, s.Address)
			}
		})
	}
	wait.Wait()
	near, seen := []server{}, map[string]bool{}
	for _, s := range d.Found { // one server can be heard at several addresses
		if s.id != "" && !seen[s.id] {
			seen[s.id] = true
			near = append(near, s)
		}
	}
	if len(helpers.of(u.ID)) > 0 {
		for _, s := range d.Found {
			if s.id == "" && !seen[s.ID] && homeID.MatchString(s.ID) && isHTTP(s.Address) && slices.Contains([]string{"emby", "jellyfin", "silo"}, s.Type) {
				seen[s.ID] = true
				s.Name = cmp.Or(short(s.Name, 60), "Media server")
				near = append(near, s)
			}
		}
	}
	return object{"near": near}, nil
}

// reachEmby finds the server at an address someone typed, before anyone signs in.
func (a *App) reachEmby(ctx context.Context, u *User, kind, typed, home string) (c Connection, _ error) {
	tries, err := addresses(typed)
	if err != nil {
		return c, err
	}
	c = Connection{Type: kind, user: u.ID}
	byApp := homeID.MatchString(home) && len(helpers.of(u.ID)) > 0
	wait := answerTime
	if byApp {
		wait /= 4 // there is another way
	}
	names := make([]string, len(tries))
	probe, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	best, errs := first(len(tries), func(int) time.Duration { return time.Second }, func(i int) error {
		var info struct{ ServerName, Version string }
		try := Connection{URL: tries[i], Trusted: u.trusts(tries[i])}
		err := fetch(probe, try.client(), "GET", try.URL+"/System/Info/Public", nil, nil, &info)
		if err == nil && info.Version == "" {
			err = errOther
		}
		names[i] = info.ServerName
		return err
	})
	if best >= 0 {
		if err := openly(tries, best); err != nil {
			return c, err
		}
		c.URL, c.Trusted, c.Name = tries[best], u.trusts(tries[best]), names[best]
	} else {
		err = errs[len(errs)-1]
	}
	if best < 0 && byApp {
		found, _ := url.Parse(tries[len(tries)-1])
		c.URL = homeURL(found, home)
		var info struct{ ServerName string }
		err = fetch(ctx, c.client(), "GET", c.URL+"/System/Info/Public", nil, nil, &info)
		c.Name = info.ServerName
	}
	var private userError
	if errors.As(err, &private) {
		return c, private
	}
	if err != nil {
		if p, _ := url.Parse(tries[0]); p != nil {
			if ip, no := netip.ParseAddr(p.Hostname()); no == nil && !publicAddress(ip) {
				return c, userError("Mizly couldn't reach that home address. If your browser asks to look on your network, choose Allow. If it doesn't ask, add the server in Chrome, Edge or the Mizly app while you're home")
			}
		}
		return c, userError("No media server answered at that address. Check it, and that Mizly can reach it")
	}
	if c.Name == "" {
		c.Name = strings.ToUpper(kind[:1]) + kind[1:]
	}
	return c, nil
}

func (a *App) addEmbyFamily(ctx context.Context, u *User, kind, typed, username, password, home string) (any, error) {
	c, err := a.reachEmby(ctx, u, kind, typed, home)
	if err != nil {
		return nil, err
	}
	return a.enterEmby(ctx, u, c, newDevice(), "/Users/AuthenticateByName", object{"Username": username, "Pw": password})
}

// people lists who a server at home shows on its own sign-in page. Many servers hide some or all of them.
func (a *App) people(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Address string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	c := Connection{URL: d.Address, Trusted: u.trusts(d.Address)}
	if tries, err := addresses(d.Address); err != nil || len(tries) != 1 {
		return nil, errBadID
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var all []struct {
		Name        string
		HasPassword bool
	}
	if err := fetch(ctx, c.client(), "GET", strings.TrimRight(c.URL, "/")+"/Users/Public", nil, nil, &all); err != nil {
		return nil, err
	}
	out := []object{}
	for _, one := range all[:min(len(all), 30)] {
		if one.Name != "" {
			out = append(out, object{"name": short(one.Name, 60), "open": !one.HasPassword})
		}
	}
	return object{"people": out}, nil
}

// newDevice is one of its own per connection, so signing in here never signs another connection out.
func newDevice() string {
	return `MediaBrowser Client="Mizly", Device="Mizly", DeviceId="` + rand.Text() + `", Version="3.0"`
}

func embyDevice(who string) http.Header {
	return http.Header{"Authorization": {who}, "X-Emby-Authorization": {who}}
}

func oneLine(token string) bool { return !strings.ContainsAny(token, "\"\r\n") }

// ---------- Plex: the person approves Mizly on Plex's own site

func plexHeaders(client, token string) http.Header {
	h := http.Header{}
	h.Set("X-Plex-Product", "Mizly")
	h.Set("X-Plex-Client-Identifier", client)
	if token != "" {
		h.Set("X-Plex-Token", token)
	}
	return h
}

func (a *App) startPlex(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var answer struct { // Plex shows people who asked for a sign-in, so their browser does that. If it couldn't, Mizly does
		ID   int
		Code string
	}
	if err := read(w, r, &answer); err != nil {
		return nil, err
	}
	pin := &plexPin{user: u.ID, client: "mizly-" + u.ID, made: time.Now()}
	if answer.ID != 0 || answer.Code != "" {
		if answer.ID < 0 || !validID.MatchString(answer.Code) {
			return nil, userError("Bad request")
		}
	} else if err := fetch(r.Context(), anywhere, "POST", plexTV+"/api/v2/pins", plexHeaders(pin.client, ""), nil, &answer); err != nil {
		return nil, userError("Plex's website isn't answering. Try again in a moment")
	}
	pin.id, pin.code = answer.ID, answer.Code
	key := rand.Text()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, p := range a.pins {
		if time.Since(p.made) > 30*time.Minute {
			delete(a.pins, k)
		}
	}
	thin(a.pins, mostRooms, func(p *plexPin) (string, time.Time) { return p.user, p.made }, u.ID)
	a.pins[key] = pin
	return object{"key": key, "client": pin.client, "code": pin.code}, nil
}

type plexServer struct {
	Name, Provides, ClientIdentifier, AccessToken string
	PublicAddress                                 string
	Owned, Presence                               bool
	Connections                                   []plexAddress
}

var plexDirect = regexp.MustCompile(`^https://(\d+)-(\d+)-(\d+)-(\d+)\.[0-9a-f]+\.plex\.direct(:\d+)$`)

// atHome lists where this server is inside its own home: the way with a certificate, which browsers need, and the plain one. Last is where its home is on the internet.
func (s plexServer) atHome() (out []string) {
	for _, c := range s.Connections {
		if m := plexDirect.FindStringSubmatch(c.URI); c.Local && m != nil {
			out = append(out, c.URI, "http://"+strings.Join(m[1:5], ".")+m[5])
		} else if c.Local {
			out = append(out, strings.TrimRight(c.URI, "/"))
		}
	}
	if s.PublicAddress != "" {
		out = append(out, s.PublicAddress)
	}
	return out
}

type plexAddress struct {
	URI          string
	Local, Relay bool
}

// ownDomains gives the plain https address of every domain in the list. Plex adds its own port to a custom domain
// that was entered without one, though such a domain usually answers on the normal https port.
func ownDomains(listed []plexAddress) (out []plexAddress) {
	for _, c := range listed {
		p, err := url.Parse(c.URI)
		if err != nil || c.Relay || net.ParseIP(p.Hostname()) != nil || !strings.Contains(p.Hostname(), ".") || strings.HasSuffix(p.Hostname(), ".plex.direct") {
			continue
		}
		plain := plexAddress{URI: "https://" + p.Hostname() + strings.TrimRight(p.Path, "/")}
		if strings.TrimRight(c.URI, "/") != plain.URI && !slices.Contains(out, plain) {
			out = append(out, plain)
		}
	}
	return out
}

// plexServers lists the servers this approval gives, or nil while the person hasn't approved yet.
func (a *App) plexServers(ctx context.Context, u *User, key string) (*plexPin, []plexServer, error) {
	a.mu.Lock()
	pin := a.pins[key]
	a.mu.Unlock()
	if pin == nil || pin.user != u.ID {
		return nil, nil, errGone
	}
	if pin.token == "" {
		var answer struct{ AuthToken string }
		if err := fetch(ctx, anywhere, "GET", plexTV+"/api/v2/pins/"+strconv.Itoa(pin.id)+"?code="+url.QueryEscape(pin.code), plexHeaders(pin.client, ""), nil, &answer); err != nil {
			return nil, nil, userError("Plex's approval ran out. Start again")
		}
		if answer.AuthToken == "" {
			return pin, nil, nil
		}
		a.mu.Lock()
		pin.token = answer.AuthToken
		a.mu.Unlock()
	}
	var all []plexServer
	if err := fetch(ctx, anywhere, "GET", plexClients+"/api/v2/resources?includeHttps=1&includeRelay=1&includeIPv6=1", plexHeaders(pin.client, pin.token), nil, &all); err != nil {
		return nil, nil, userError("Plex's website isn't answering. Try again in a moment")
	}
	servers := slices.DeleteFunc(all, func(s plexServer) bool { return !strings.Contains(s.Provides, "server") || s.AccessToken == "" })
	return pin, servers, nil
}

func (a *App) checkPlex(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	pin, servers, err := a.plexServers(r.Context(), u, r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	out := []object{}
	for _, s := range servers {
		go a.lookFor(u, pin, s)()
		out = append(out, object{"id": s.ClientIdentifier, "name": s.Name, "owned": s.Owned})
	}
	return object{"approved": pin.token != "", "servers": out}, nil
}

// addPlex adds every chosen server, and says what went wrong with the ones that didn't work.
func (a *App) addPlex(ctx context.Context, u *User, key string, ids []string) (any, error) {
	pin, servers, err := a.plexServers(ctx, u, key)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > 50 {
		return nil, userError("Pick a server from the list")
	}
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { errs[i] = a.addPlexServer(ctx, u, pin, servers, id) })
	}
	wg.Wait()
	failed := object{}
	for i, err := range errs {
		if err != nil {
			failed[ids[i]] = explain(err)
		}
	}
	if len(failed) == 0 { // otherwise they may want to try the rest again
		a.mu.Lock()
		delete(a.pins, key)
		a.mu.Unlock()
	}
	return object{"failed": failed}, nil
}

func (a *App) addPlexServer(ctx context.Context, u *User, pin *plexPin, servers []plexServer, id string) error {
	at := slices.IndexFunc(servers, func(s plexServer) bool { return s.ClientIdentifier == id })
	if at < 0 {
		return userError("Pick a server from the list")
	}
	s := servers[at]
	home := s.atHome()
	address, err := a.lookFor(u, pin, s)()
	for _, at := range home { // Mizly can't get there, but the person's own app may be in the same home
		p, bad := url.Parse(at)
		if err == nil || bad != nil || p.Scheme != "http" || len(helpers.of(u.ID)) == 0 {
			continue
		}
		inside := Connection{Type: "plex", URL: homeURL(p, id), user: u.ID}
		if inside.serverID(ctx) == id {
			address, err = inside.URL, nil
		}
	}
	if err != nil {
		a.mu.Lock()
		delete(pin.found, id) // look again next time
		a.mu.Unlock()
		return err
	}
	_, err = a.save(ctx, u, Connection{Type: "plex", Name: s.Name, URL: address, Token: s.AccessToken, Home: home, Machine: id}, "", s.ways()...)
	return err
}

// lookFor gives the search for a server's address, which runs only once however often it's asked for.
func (a *App) lookFor(u *User, pin *plexPin, s plexServer) func() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if pin.found == nil {
		pin.found = map[string]func() (string, error){}
	}
	if pin.found[s.ClientIdentifier] == nil {
		pin.found[s.ClientIdentifier] = sync.OnceValues(func() (string, error) { return findPlex(u, pin.client, s) })
	}
	return pin.found[s.ClientIdentifier]
}

func (s plexServer) ranked() []plexAddress {
	all := slices.Concat(s.Connections, ownDomains(s.Connections))
	rank := func(c plexAddress) int {
		switch {
		case c.Relay:
			return 3
		case c.Local:
			return 0
		case strings.HasPrefix(c.URI, "https:"):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(all, func(x, y plexAddress) int { return rank(x) - rank(y) })
	return all
}

// ways are all its addresses, for an app that isn't always at home.
func (s plexServer) ways() []string {
	var all []string
	for _, c := range s.ranked() {
		all = append(all, strings.TrimRight(c.URI, "/"))
	}
	return all
}

// findPlex tries every address Plex lists for a server and takes the best that answers: home network, direct (secure first), relay.
func findPlex(u *User, client string, s plexServer) (string, error) {
	all := s.ranked()
	probe, cancel := context.WithTimeout(context.Background(), answerTime)
	defer cancel()
	best, errs := first(len(all), func(i int) time.Duration {
		if all[i].Relay { // slow to watch through, so give a direct address a real chance
			return answerTime / 3
		}
		return answerTime / 20
	}, func(i int) error {
		address := strings.TrimRight(all[i].URI, "/")
		try := Connection{URL: address, Trusted: u.trusts(address)}
		var answer struct {
			MediaContainer struct{ MachineIdentifier string }
		}
		err := fetch(probe, try.client(), "GET", address+"/identity", plexHeaders(client, ""), nil, &answer)
		if err == nil && answer.MediaContainer.MachineIdentifier != s.ClientIdentifier {
			err = errOther
		}
		return err
	})
	if best >= 0 {
		return strings.TrimRight(all[best].URI, "/"), nil
	}
	var direct, relay error
	for i, c := range all {
		switch {
		case c.Relay:
			relay = errs[i]
		case !c.Local && (direct == nil || errors.As(errs[i], new(statusError))): // an answer says more than silence
			direct = errs[i]
		}
	}
	return "", userError(unreached(s, direct, relay))
}

// unreached says why none of a server's addresses worked, as far as Mizly can tell. It never names an address.
func unreached(s plexServer, direct, relay error) string {
	who := "Its owner needs to"
	if s.Owned {
		who = "You need to"
	}
	if !s.Presence {
		return "Plex says " + s.Name + " is offline. " + who + " turn it on, or check its internet connection"
	}
	if direct == nil && relay == nil {
		return s.Name + " can only be reached from its own home network. " + who + " turn on Remote Access in Plex, or enter the server's domain there under Network, Custom server access URLs"
	}
	why := direct
	if why == nil {
		why = relay
	}
	var status statusError
	var certificate *tls.CertificateVerificationError
	var name *net.DNSError
	reason := "it didn't answer in time, so a firewall or closed port is likely"
	switch {
	case errors.As(why, &status):
		reason = "it answered HTTP " + strconv.Itoa(int(status))
	case errors.As(why, &certificate):
		reason = "its security certificate isn't valid"
	case errors.As(why, &name):
		reason = "its address couldn't be looked up"
	case errors.Is(why, syscall.ECONNREFUSED):
		reason = "it refused the connection, so its port is probably closed"
	case errors.Is(why, errOther):
		reason = "something else answered at its address"
	case errors.Is(why, syscall.ENETUNREACH), errors.Is(why, syscall.EHOSTUNREACH):
		reason = "there's no route to its address"
	}
	return s.Name + " is online, but Mizly's server couldn't connect: " + reason + ". " + who + " check Remote Access in Plex, or the domain there under Network, Custom server access URLs"
}
