package main

// New versions of Mizly wait until its owner agrees. Only on the owner's own server, where deploy/mizly-release leaves what's waiting and reads the answer.
// The keys aren't in reach of this program: it can only say yes to what GitHub built, and mizly-release checks that.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type waitingVersion struct {
	Project string `json:"project"`
	Tag     string `json:"tag"`
	Commit  string `json:"commit"`
	See     string `json:"see"`
	Changes string `json:"changes"`
	Agreed  bool   `json:"agreed"`
}
type signing struct {
	At      int64            `json:"at"`      // when mizly-release last looked
	Trouble string           `json:"trouble"` // why it couldn't sign
	Waiting []waitingVersion `json:"waiting"`
}

var signingLock sync.Mutex

func signingFile(name string) string { return filepath.Join(env("DATA_DIR", "data"), "signing", name) }

// readSigning gives nothing on a server that isn't the owner's.
func readSigning() (*signing, error) {
	raw, err := os.ReadFile(signingFile("ask.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	out := &signing{}
	if err != nil || json.Unmarshal(raw, out) != nil {
		return nil, errors.New("signing/ask.json can't be read")
	}
	yes, _ := os.ReadFile(signingFile("yes"))
	for n := range out.Waiting {
		w := &out.Waiting[n]
		w.Agreed = slices.Contains(strings.Split(string(yes), "\n"), w.Project+" "+w.Commit)
	}
	return out, nil
}

func (a *App) owner(next userHandler) handler {
	return a.admin(func(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
		if u.Role != "owner" {
			return nil, errAdmin
		}
		return next(w, r, u)
	})
}

// sign agrees to exactly the version that was shown. If a newer one came in between, that one needs its own yes.
func (a *App) sign(w http.ResponseWriter, r *http.Request, _ *User) (any, error) {
	var d struct{ Project, Commit string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	signingLock.Lock()
	defer signingLock.Unlock()
	now, err := readSigning()
	if err != nil {
		return nil, err
	}
	if now == nil || !slices.ContainsFunc(now.Waiting, func(w waitingVersion) bool { return w.Project == d.Project && w.Commit == d.Commit }) {
		return nil, userError("That version isn't waiting any more. Look again")
	}
	yes := d.Project + " " + d.Commit + "\n"
	for _, w := range now.Waiting {
		if w.Agreed && w.Project != d.Project {
			yes += w.Project + " " + w.Commit + "\n"
		}
	}
	if err := os.WriteFile(signingFile("yes"), []byte(yes), 0o600); err != nil {
		return nil, err
	}
	return readSigning()
}
