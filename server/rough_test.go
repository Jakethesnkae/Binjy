package main

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	gofiles "go/token"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// nonsense makes up answers with the names and kinds that Mizly's own code reads, but with parts missing, empty or wrong.
type nonsense struct {
	fields map[string]ast.Expr
	names  []string
	types  map[string]ast.Expr
}

func readNonsense(t *testing.T) *nonsense {
	n := &nonsense{fields: map[string]ast.Expr{}, types: map[string]ast.Expr{}}
	files, _ := os.ReadDir(".")
	for _, f := range files {
		tree, err := parser.ParseFile(gofiles.NewFileSet(), f.Name(), nil, 0)
		if err != nil {
			continue // not Go
		}
		ast.Inspect(tree, func(x ast.Node) bool {
			switch x := x.(type) {
			case *ast.TypeSpec:
				n.types[x.Name.Name] = x.Type
			case *ast.StructType:
				for _, f := range x.Fields.List {
					for _, name := range f.Names {
						if name.IsExported() {
							n.fields[nameOf(name.Name, f.Tag)] = f.Type
						}
					}
				}
			}
			return true
		})
	}
	n.names = slices.Sorted(maps.Keys(n.fields))
	if len(n.names) < 200 {
		t.Fatal("only found", len(n.names), "names")
	}
	return n
}

func nameOf(name string, tag *ast.BasicLit) string {
	if tag != nil {
		raw, _ := strconv.Unquote(tag.Value)
		if as, _, _ := strings.Cut(reflect.StructTag(raw).Get("json"), ","); as != "" {
			return as
		}
	}
	return name
}

func (n *nonsense) object(r *rand.Rand, deep int) any {
	o := map[string]any{}
	for range 40 + r.IntN(200) {
		name := n.names[r.IntN(len(n.names))]
		o[name] = n.of(r, n.fields[name], deep-1)
	}
	return o
}

func (n *nonsense) of(r *rand.Rand, kind ast.Expr, deep int) any {
	if r.IntN(12) == 0 {
		return nil
	}
	switch k := kind.(type) {
	case *ast.StarExpr:
		return n.of(r, k.X, deep)
	case *ast.ArrayType:
		all := []any{}
		for range r.IntN(4) * min(1, max(0, deep)) {
			all = append(all, n.of(r, k.Elt, deep-1))
		}
		return all
	case *ast.MapType:
		if deep < 1 {
			return object{}
		}
		return object{[]string{"s", "320", "", "x"}[r.IntN(4)]: n.of(r, k.Value, deep-1)}
	case *ast.StructType:
		o := object{}
		for _, f := range k.Fields.List {
			for _, name := range f.Names {
				if r.IntN(5) > 0 && deep > 0 {
					o[nameOf(name.Name, f.Tag)] = n.of(r, f.Type, deep-1)
				}
			}
		}
		return o
	case *ast.Ident:
		switch k.Name {
		case "string":
			return []string{"", "x", "1", "../..", "1:2:3", "-", "h264", "srt", "Movie", "Episode", "movie", "show", "Video", "Audio", "Subtitle", "Series", "Season", "/a?b", "::", "é", "2024-01-01", "s"}[r.IntN(22)]
		case "int", "int64":
			return []any{0, -1, 1, 2, 3, 1 << 50, -(1 << 50)}[r.IntN(7)]
		case "float64":
			return []any{0, -1, 1.5, 1e300, -1e300, 7.9}[r.IntN(6)]
		case "bool":
			return r.IntN(2) == 0
		}
		if of, ok := n.types[k.Name]; ok {
			return n.of(r, of, deep)
		}
	}
	return []any{nil, "x", 3, object{}, []any{}}[r.IntN(5)]
}

// A media server that is broken, or not one at all, may not work, but must never stop Mizly for everyone.
func TestNonsense(t *testing.T) {
	made, times := readNonsense(t), 400
	if s := os.Getenv("NONSENSE"); s != "" {
		times, _ = strconv.Atoi(s)
	}
	for _, kind := range []string{"plex", "jellyfin", "emby", "silo"} {
		good := 0
		for seed := range uint64(times) {
			media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				r := rand.New(rand.NewPCG(seed, uint64(len(q.URL.Path))))
				w.Header().Set("Content-Type", "application/json")
				var said any = made.object(r, 7)
				if r.IntN(6) == 0 {
					said = []any{said, nil, said}
				}
				json.NewEncoder(w).Encode(said)
			}))
			on := adapterFor(Connection{Type: kind, URL: media.URL, Trusted: true, UserID: "u", Token: "t", ID: "c"})
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			try := func(what string, f func() error) {
				defer func() {
					if e := recover(); e != nil {
						t.Errorf("%s, %s, seed %d: %v", kind, what, seed, e)
					}
				}()
				if f() == nil {
					good++
				}
			}
			var libraries []Library
			try("Libraries", func() (err error) { libraries, err = on.Libraries(ctx); return })
			for _, job := range on.Rows(append(libraries, Library{ID: "1", Kind: "movie"}, Library{ID: "2", Kind: "show"})) {
				try("Rows", func() error { _, err := job(ctx); return err })
			}
			for _, of := range []string{"movie", "show"} {
				try("Items", func() error { _, err := on.Items(ctx, "1", of, Look{}, 0, 50); return err })
				try("Genres", func() error { _, err := on.Genres(ctx, "1", of); return err })
			}
			try("Search", func() error { _, err := on.Search(ctx, "x"); return err })
			for _, what := range []string{"like", "person", "collections", "playlists", "collection", "playlist", "extras"} {
				try("More "+what, func() error { _, err := on.More(ctx, what, "1"); return err })
			}
			try("Item", func() error { _, err := on.Item(ctx, "1"); return err })
			for _, w := range []Want{{ID: "1"}, {ID: "1", Sub: "3", Audio: "1", Draw: true, Kbps: 4000, Can: []string{"hevc", "mkv"}}, {ID: "1", On: "android", Can: []string{"nothing"}}} {
				try("Play", func() error {
					p, err := on.Play(ctx, w)
					if err == nil {
						on.Remember(ctx, p, Place{At: 1, Length: 2}, "progress")
						on.Ping(ctx, p)
						on.Stop(ctx, p)
					}
					return err
				})
			}
			try("Looks", func() error { _, err := on.Looks(ctx, "1"); return err })
			try("Original", func() error { _, err := on.Original(ctx, "1"); return err })
			try("Playing", func() error { _, err := on.Playing(ctx); return err })
			try("Mark", func() error { return on.Mark(ctx, "1", []string{"watched", "save", "forget"}[seed%3], 0) })
			try("MayDownload", func() error { _, err := on.MayDownload(ctx); return err })
			try("FindSubs", func() error { _, err := on.FindSubs(ctx, "1", "en"); return err })
			try("AddSub", func() error { on.MayFindSubs(ctx); return on.AddSub(ctx, "1", fmt.Sprint(seed%9)) })
			stop()
			media.Close()
		}
		t.Logf("%s: %d answers were taken as good", kind, good)
		if good < times {
			t.Errorf("%s: only %d of the answers got as far as being read", kind, good)
		}
	}
}

// A server that takes the question but never answers must not empty Home for the others.
func TestHomeWithSilentServer(t *testing.T) {
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer silent.Close()
	fine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/UserViews" {
			fmt.Fprint(w, `{"Items":[{"Name":"Movies","Id":"m","CollectionType":"movies"}]}`)
			return
		}
		fmt.Fprint(w, `{"Items":[{"Id":"1","Type":"Movie","Name":"Harbor Lights"}]}`)
	}))
	defer fine.Close()
	for _, kind := range []string{"jellyfin", "plex"} {
		all := sources{adapterFor(Connection{Type: kind, URL: silent.URL, Trusted: true, ID: "a", Name: "Silent"}), adapterFor(Connection{Type: "jellyfin", URL: fine.URL, Trusted: true, ID: "b", Name: "Fine"})}
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		home := all.Home(ctx)
		stop()
		if rows, problems := home["rows"].([]Row), home["errors"].([]Problem); len(rows) == 0 || rows[0].ServerName != "Fine" || len(problems) != 1 || problems[0].Server != "Silent" {
			t.Errorf("%s: rows %v, problems %v", kind, rows, problems)
		}
	}
}

// A server that answered before and is slow now doesn't hold up Home: what it had is there, and its new answer comes the next time.
func TestHomeWithSlowServer(t *testing.T) {
	var slow atomic.Bool
	var name atomic.Value
	name.Store("Old film")
	den := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() {
			time.Sleep(homePatience + 500*time.Millisecond)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/UserViews" {
			fmt.Fprint(w, `{"Items":[{"Name":"Movies","Id":"m","CollectionType":"movies"}]}`)
			return
		}
		fmt.Fprintf(w, `{"Items":[{"Id":"1","Type":"Movie","Name":%q}]}`, name.Load())
	}))
	defer den.Close()
	all := sources{adapterFor(Connection{Type: "jellyfin", URL: den.URL, Token: "slow", Trusted: true, ID: "slow", Name: "Den"})}
	title := func() string { return all.Home(t.Context())["rows"].([]Row)[0].Items[0].Title }
	if got := title(); got != "Old film" {
		t.Fatal(got)
	}
	slow.Store(true)
	name.Store("New film")
	from := time.Now()
	if got := title(); got != "Old film" || time.Since(from) > homePatience+400*time.Millisecond {
		t.Error(got, time.Since(from))
	}
	slow.Store(false)
	if got := title(); got != "New film" {
		t.Error(got)
	}
}

// A mistake in Mizly's own code with one server stays with that server.
func TestGatherSurvives(t *testing.T) {
	on := adapterFor(Connection{Name: "Odd"})
	got, problems := gather(t.Context(), []job[int]{{on, func(context.Context) (int, error) { panic("oh") }}, {on, func(context.Context) (int, error) { return 7, nil }}})
	if got[1] != 7 || len(problems) != 1 {
		t.Error(got, problems)
	}
}
