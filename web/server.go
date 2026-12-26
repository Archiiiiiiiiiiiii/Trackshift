package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"trackshift/internal/discovery"
	"trackshift/internal/jobs"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

//go:embed static
var assets embed.FS

type api struct {
	en      *jobs.Engine
	preview chan struct{}
}
type endpoint func(*http.Request) (any, error)

func handle(f endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		data, e := f(r)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
	}
}
func New(en *jobs.Engine, password string) http.Handler {
	a := api{en, make(chan struct{}, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/events", a.events)
	mux.HandleFunc("GET /api/browse", handle(a.browse))
	mux.HandleFunc("GET /api/details", handle(a.details))
	mux.HandleFunc("GET /api/jobs", handle(func(r *http.Request) (any, error) { return en.List() }))
	mux.HandleFunc("GET /api/config", handle(func(r *http.Request) (any, error) { return en.Config(), nil }))
	mux.HandleFunc("POST /api/config", handle(func(r *http.Request) (any, error) {
		var c jobs.Config
		if e := json.NewDecoder(r.Body).Decode(&c); e != nil {
			return nil, e
		}
		return true, en.Configure(c)
	}))
	mux.HandleFunc("POST /api/batch", handle(func(r *http.Request) (any, error) {
		var pair struct {
			A, B  string
			Movie bool
		}
		if e := json.NewDecoder(r.Body).Decode(&pair); e != nil {
			return nil, e
		}
		return en.Submit(pair.A, pair.B, pair.Movie)
	}))
	mux.HandleFunc("POST /api/action", handle(a.action))
	mux.HandleFunc("POST /api/frame", handle(a.frame))
	sub, _ := fs.Sub(assets, "static")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	want := sha256.Sum256([]byte("admin:" + password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; img-src 'self' data:; form-action 'self'")
		if r.URL.Path == "/healthz" && r.Method == "GET" {
			w.Write([]byte("ok"))
			return
		}
		user, pass, ok := r.BasicAuth()
		got := sha256.Sum256([]byte(user + ":" + pass))
		if !ok || len(password) < 16 || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="TrackShift", charset="UTF-8"`)
			http.Error(w, "Anmeldung erforderlich", 401)
			return
		}
		if r.Method != "GET" && (r.Header.Get("X-TrackShift") != "1" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site") {
			http.Error(w, "Nur lokale JSON-Anfragen zulässig", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (a api) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	changed := a.en.Changes()
	fmt.Fprint(w, "data: update\n\n")
	for {
		fl.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-changed:
			changed = a.en.Changes()
			fmt.Fprint(w, "data: update\n\n")
		case <-tick.C:
			fmt.Fprint(w, ": keepalive\n\n")
		}
	}
}
func (a api) browse(r *http.Request) (any, error) {
	q := r.URL.Query()
	roots := a.en.Config().Roots
	settings := q.Get("settings") == "1"
	if settings {
		roots = a.en.Bounds
	}
	root := map[string]string{"A": roots.A, "B": roots.B, "Series": roots.Series, "Movies": roots.Movies, "Archive": roots.Archive}[q.Get("role")]
	dir := q.Get("path")
	if dir == "" {
		dir = root
	}
	if e := storage.Safe(root, dir); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	type entry struct {
		Name, Path string
		Dir        bool
	}
	out := []entry{}
	for _, f := range entries {
		if strings.HasPrefix(f.Name(), ".") || f.Type()&os.ModeSymlink != 0 {
			continue
		}
		if f.IsDir() || !settings && f.Type().IsRegular() && discovery.Media(f.Name()) {
			out = append(out, entry{f.Name(), filepath.Join(dir, f.Name()), f.IsDir()})
		}
	}
	parent := ""
	if dir != root {
		parent = filepath.Dir(dir)
	}
	return map[string]any{"dir": dir, "parent": parent, "entries": out}, nil
}
func (a api) action(r *http.Request) (any, error) {
	var v jobs.Request
	if e := json.NewDecoder(r.Body).Decode(&v); e != nil {
		return nil, e
	}
	switch v.Action {
	case "delete", "deleteBatch", "restore", "reconcile":
		return true, a.en.Manage(r.Context(), v)
	case "reset":
		if v.Confirm != "RESET" {
			return nil, errors.New("Bestätigung fehlt")
		}
		return true, a.en.Reset()
	}
	return true, a.en.Action(v)
}
func (a api) details(r *http.Request) (any, error) {
	j, e := a.en.Get(r.URL.Query().Get("id"))
	if e != nil {
		return nil, e
	}
	av, _ := a.en.Metadata(j.Pair.A)
	bv, _ := a.en.Metadata(j.Pair.B)
	return map[string]any{"Job": j, "A": av.Raw, "B": bv.Raw}, nil
}
func (a api) frame(r *http.Request) (any, error) {
	select {
	case a.preview <- struct{}{}:
		defer func() { <-a.preview }()
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	var v struct {
		ID, Role string
		A, B     int64
		Dir      int
		Find     bool
	}
	if e := json.NewDecoder(r.Body).Decode(&v); e != nil {
		return nil, e
	}
	j, e := a.en.Get(v.ID)
	if e != nil {
		return nil, e
	}
	if j.State != "review" {
		return nil, errors.New("Vorschau nur in Prüfung")
	}
	c := a.en.Config()
	tool := media.Tool{Threads: c.Threads}
	var sources [2]media.Source
	for i, f := range j.Files {
		if e = storage.Safe([]string{c.A, c.B}[i], f.Path); e != nil {
			return nil, e
		}
		if f.Original.Size == 0 {
			return nil, errors.New("Zuerst Dateien zuordnen und analysieren")
		}
		if e = storage.Check(f.Path, f.Original); e != nil {
			return nil, e
		}
		d, err := a.en.Metadata(f.Path)
		if err != nil {
			return nil, err
		}
		sources[i] = media.Source{Path: f.Path, Info: d}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	s, pos := sources[0], v.A
	if v.Role == "B" {
		s = sources[1]
		pos = v.B
	}
	if v.A < 0 || v.B < 0 || v.A > sources[0].Length || v.B > sources[1].Length {
		return nil, errors.New("Zeit außerhalb des Videos")
	}
	if v.Find {
		pos, e = tool.Nearby(ctx, sources[0], sources[1], v.A, v.B)
		if e != nil {
			return nil, e
		}
		s = sources[1]
	}
	ts, data, e := tool.Preview(ctx, s, pos, v.Dir)
	if e != nil {
		return nil, e
	}
	return map[string]any{"time": ts, "pts": ts + s.VStart, "length": s.Length, "image": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)}, nil
}
