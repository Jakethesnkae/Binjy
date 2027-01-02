package main

// Mizly inside an app: one person, on their own device, without accounts. It stands in for the sign-in service.
// The app starts this program, and the program stops when the app does.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const localPort = 48842 // the same each time if it can be, because browsers keep a page's things by address

type kept struct {
	Connection
	Account string   `json:"account"`
	Ways    []string `json:"ways"` // every address the server may answer at, the best first
	checked time.Time
	strange bool // another server answers at its address, such as on the network of a hotel
}

type local struct {
	mu   sync.Mutex
	file string
	lock cipher.AEAD
	key  string // the app's page shows this, so nothing else on the device can use this Mizly
	has  struct {
		person
		Others []*person `json:"others,omitempty"`
		Parent []byte    `json:"parent,omitempty"` // the PIN to leave a child's profile, like person.PIN
		// Wrong PINs in a row, kept so that starting Mizly again gives no new tries.
		Wrong   int       `json:"wrong,omitempty"`
		WrongAt time.Time `json:"wrongAt,omitzero"`
	}
	locked bool // nobody has said who is watching yet
}

// openLocal reads what this device keeps. The app gives the key that locks it; without one there is a file with one next to it.
func openLocal(folder, key string) (*local, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		at := filepath.Join(folder, "key")
		if raw, err = os.ReadFile(at); err != nil || len(raw) != 32 { // it was cut off while it was written
			raw = make([]byte, 32)
			rand.Read(raw)
			if err := replaceFile(at, raw); err != nil {
				return nil, err
			}
		}
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	l := &local{file: filepath.Join(folder, "device.bin"), key: rand.Text()}
	l.lock, _ = cipher.NewGCM(block)
	l.has.Prefs = json.RawMessage("{}")
	sealed, err := os.ReadFile(l.file)
	if errors.Is(err, os.ErrNotExist) {
		l.has.ID = rand.Text()
		return l, l.save()
	} else if err != nil {
		return nil, err
	}
	n := l.lock.NonceSize()
	var plain []byte
	if err = errors.New("too short"); len(sealed) > n {
		plain, err = l.lock.Open(nil, sealed[:n], sealed[n:], nil)
	}
	if err == nil {
		err = json.Unmarshal(plain, &l.has)
	}
	if err != nil { // the key is another one now, such as after moving to a new computer: they connect their servers again
		log.Print("couldn't open what this device kept: ", err)
		os.Rename(l.file, l.file+".old")
		l.has.ID, l.has.Connections = rand.Text(), nil
		return l, l.save()
	}
	l.locked = l.mustChoose()
	return l, nil
}

func (l *local) save() error { // call with mu held
	plain, err := json.Marshal(l.has)
	if err != nil {
		return err
	}
	nonce := make([]byte, l.lock.NonceSize())
	rand.Read(nonce)
	return replaceFile(l.file, l.lock.Seal(nonce, nonce, plain, nil))
}

// replaceFile writes a file so that the old one stays whole until the new one is.
func replaceFile(name string, data []byte) error {
	f, err := os.OpenFile(name+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil { // on the disk first: people pull the plug on a TV
		return err
	}
	return os.Rename(name+".new", name)
}

// ask answers what the sign-in service would.
func (l *local) ask(method, path, cookie string, body, out any) error {
	raw, _ := json.Marshal(body)
	name, _, _ := strings.Cut(path, "?")
	answer, err := l.answer(method+" "+name, cookie, raw)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if name != "session" {
		answer = object{"data": answer}
	}
	raw, err = json.Marshal(answer)
	return errors.Join(err, json.Unmarshal(raw, out))
}

func (l *local) answer(what, cookie string, body []byte) (any, error) {
	if what == "GET session" {
		if !l.knows(cookie) || l.waits() {
			return nil, nil
		}
		l.settle()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch what {
	case "GET session":
		all := []Connection{}
		for _, c := range l.has.Connections {
			one := c.Connection
			one.Trusted, one.Own = true, true
			if c.strange { // it counts as away, and nothing is asked there
				one.URL = ""
			}
			all = append(all, one)
		}
		return object{"id": l.has.ID, "role": "owner", "connections": all, "kids": l.has.Kids}, nil
	case "GET prefs":
		return l.has.Prefs, nil
	case "POST prefs":
		l.has.Prefs = bytes.Clone(body)
		return l.has.Prefs, l.save()
	case "POST connections":
		var d struct {
			Add    *kept
			Remove string
		}
		if err := json.Unmarshal(body, &d); err != nil {
			return nil, err
		}
		if d.Add != nil {
			at := slices.IndexFunc(l.has.Connections, func(c *kept) bool {
				return c.Type == d.Add.Type && (c.URL == d.Add.URL || slices.Contains(d.Add.Ways, c.URL))
			})
			if at >= 0 {
				d.Add.ID = l.has.Connections[at].ID
				l.has.Connections[at] = d.Add
			} else {
				d.Add.ID = rand.Text()[:12]
				l.has.Connections = append(l.has.Connections, d.Add)
			}
		}
		l.has.Connections = slices.DeleteFunc(l.has.Connections, func(c *kept) bool { return c.ID == d.Remove })
		if err := l.save(); err != nil {
			return nil, err
		}
		fallthrough
	case "GET connections":
		all := []object{}
		for _, c := range l.has.Connections {
			all = append(all, object{"id": c.ID, "type": c.Type, "name": c.Name, "account": c.Account, "url": c.URL, "mine": true, "open": false, "shared": []string{}})
		}
		return object{"connections": all}, nil
	}
	return nil, userError("This isn't there without a Mizly server")
}

// settle picks the best address of each server that has several, because a laptop or phone isn't always at home.
// Away from home another server may answer at the same number, so only the right one is told the sign-in.
func (l *local) settle() {
	l.mu.Lock()
	var due []*kept
	for _, c := range l.has.Connections {
		if (len(c.Ways) > 1 || len(c.Ways) == 1 && !secure(c.URL)) && time.Since(c.checked) > time.Minute {
			c.checked = time.Now()
			due = append(due, c)
		}
	}
	l.mu.Unlock()
	var wait sync.WaitGroup
	for _, c := range due {
		id, last := c.Machine, c.URL
		wait.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			said := make([]string, len(c.Ways))
			best, errs := first(len(c.Ways), func(int) time.Duration { return 700 * time.Millisecond }, func(i int) error {
				var answer struct {
					MediaContainer struct{ MachineIdentifier string }
				}
				err := fetch(ctx, anywhere, "GET", c.Ways[i]+"/identity", nil, nil, &answer)
				said[i] = answer.MediaContainer.MachineIdentifier
				// One added before December 2026 has no name yet. It's learned where nobody else can answer, or where it was last.
				if err == nil && (said[i] == "" || said[i] != id && (id != "" || !secure(c.Ways[i]) && c.Ways[i] != last)) {
					err = errOther
				}
				return err
			})
			l.mu.Lock()
			defer l.mu.Unlock()
			at := slices.Index(c.Ways, c.URL)
			c.strange = best < 0 && at >= 0 && errors.Is(errs[at], errOther)
			if best >= 0 && (c.URL != c.Ways[best] || c.Machine == "") {
				c.URL, c.Machine = c.Ways[best], said[best]
				if err := l.save(); err != nil {
					log.Print("couldn't keep an address: ", err)
				}
			}
		})
	}
	wait.Wait()
}

// secure says whether an address proves with a certificate that nobody else answers there.
func secure(address string) bool { return strings.HasPrefix(address, "https:") }

func (l *local) waits() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked
}

func (l *local) knows(cookie string) bool {
	for _, one := range strings.Split(cookie, "; ") {
		if v, ok := strings.CutPrefix(one, "mizly="); ok && subtle.ConstantTimeCompare([]byte(v), []byte(l.key)) == 1 {
			return true
		}
	}
	return false
}

// routes stand in for the sign-in service's own. The app opens /open/<key> once, which lets its page in.
func (l *local) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /open/{key}", func(w http.ResponseWriter, r *http.Request) {
		if !l.knows("mizly=" + r.PathValue("key")) {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "mizly", Value: l.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}) // Lax, because Plex's site sends people back here
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.Handle("GET /api/auth/options", handler(func(http.ResponseWriter, *http.Request) (any, error) {
		return object{"setup": false}, nil
	}))
	mux.Handle("GET /api/auth/get-session", handler(func(w http.ResponseWriter, r *http.Request) (any, error) {
		if !l.knows(strings.Join(r.Header["Cookie"], "; ")) {
			return nil, errSignIn
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.locked {
			return object{"user": nil}, nil
		}
		return object{"user": object{"id": l.has.ID, "name": cmp.Or(l.has.Name, "You"), "email": "", "role": "owner", "local": true, "kids": l.has.Kids}}, nil
	}))
}

// openHere makes this the Mizly of one person on their own device.
func (a *App) openHere(ctx context.Context, folder, key string) (err error) {
	if a.local, err = openLocal(folder, key); err != nil {
		return err
	}
	a.pages = newPagesIn(folder, strings.Fields(env("MIZLY_PAGES", cloudPages+" "+githubPages))...)
	go a.pages.keepLooking(ctx, 10*time.Minute)
	if a.shelf = openShelf(folder); a.shelf != nil {
		go a.keepLoading(ctx)
	}
	videoMost = 1e9 // it never leaves this device
	return nil
}

// listenLocal takes the usual port on this device, or the next one that's free, and tells the app which.
func listenLocal(key string) (net.Listener, error) {
	var last error
	for port := localPort; port < localPort+20; port++ {
		on, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			fmt.Printf("mizly http://127.0.0.1:%d/open/%s\n", port, key)
			return on, nil
		}
		last = err
	}
	return nil, last
}
