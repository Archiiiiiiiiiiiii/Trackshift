package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"trackshift/internal/discovery"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

type Roots struct{ A, B, Series, Movies, Archive string }
type Config struct {
	Roots
	Threads, Workers int
	Overlap          bool
	Limits           media.Limits
}

func Defaults(r Roots) Config {
	return Config{r, 2, 1, false, media.Limits{Windows: 48, Range: 30, Seconds: 150}}
}
func (r Roots) all() []string { return []string{r.A, r.B, r.Series, r.Movies, r.Archive} }
func (c Config) validate(bound Roots) error {
	for i, p := range c.Roots.all() {
		if e := storage.Safe(bound.all()[i], p); e != nil {
			return e
		}
		if e := storage.RequireDir(p); e != nil {
			return e
		}
		for _, q := range c.Roots.all()[:i] {
			x, _ := os.Stat(p)
			y, _ := os.Stat(q)
			if storage.Inside(p, q) || storage.Inside(q, p) || (x != nil && y != nil && os.SameFile(x, y)) {
				return fmt.Errorf("Verzeichnisse überschneiden sich %s und %s", p, q)
			}
		}
	}
	if c.Workers < 1 || c.Workers > 3 || c.Threads < 1 || c.Threads > 16 || c.Limits.Windows < 6 || c.Limits.Windows > 150 || c.Limits.Range < 1 || c.Limits.Range > 50 || c.Limits.Seconds < 5 || c.Limits.Seconds > 3600 {
		return fmt.Errorf("Ressourcenlimit ungültig")
	}
	return nil
}

type File struct {
	Path, Archive, Status string
	Original, Stored      storage.Stamp
}
type Mark struct{ A, B int64 }
type Job struct {
	PartID                                                                           string
	ID, Batch, State, Reason, Warning, Series, Selected, Target, Part, Mode, Profile string
	Pair                                                                             discovery.Pair
	Movie, Published, Manual, Skipped, Validated                                     bool
	Created, Updated                                                                 int64
	Times                                                                            map[string]int64
	Files                                                                            [2]File
	Out                                                                              storage.Stamp
	Result                                                                           media.Result
	Marks                                                                            []Mark
}
type Engine struct {
	db      *sql.DB
	mu      sync.Mutex
	config  Config
	Bounds  Roots
	active  map[string]context.CancelFunc
	stop    map[string]string
	wake    chan struct{}
	write   chan struct{}
	changed chan struct{}
	wg      sync.WaitGroup
}

const schema = `
CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY,state TEXT NOT NULL, data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS queue ON jobs(state);
CREATE TABLE IF NOT EXISTS events(id TEXT,state TEXT,at INTEGER,detail TEXT);
CREATE TABLE IF NOT EXISTS config(id INTEGER PRIMARY KEY,data BLOB);
CREATE TABLE IF NOT EXISTS probes(path TEXT PRIMARY KEY,stamp TEXT,data BLOB);
CREATE TABLE IF NOT EXISTS history(id TEXT PRIMARY KEY,series TEXT,season TEXT,profile TEXT,offset INTEGER,manual INTEGER,ok INTEGER,details BLOB);
PRAGMA user_version=1;`

func encode(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func Open(path string, bounds Roots) (*Engine, error) {
	c := Defaults(bounds)
	if e := c.validate(bounds); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	fail := func(e error) (*Engine, error) { db.Close(); return nil, e }
	if _, e = db.Exec("PRAGMA locking_mode=EXCLUSIVE; PRAGMA busy_timeout=3000; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL;"); e != nil {
		return fail(e)
	}
	var ver int
	if e = db.QueryRow("PRAGMA user_version").Scan(&ver); e != nil || ver > 1 {
		return fail(fmt.Errorf("Unbekannte Datenbankversion %d %v", ver, e))
	}
	if _, e = db.Exec(schema); e != nil {
		return fail(e)
	}
	var b []byte
	if e = db.QueryRow("SELECT data FROM config WHERE id=1").Scan(&b); e == nil {
		if e = json.Unmarshal(b, &c); e != nil {
			return fail(e)
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return fail(e)
	}
	if e = c.validate(bounds); e != nil {
		return fail(e)
	}
	en := &Engine{db: db, config: c, Bounds: bounds, active: map[string]context.CancelFunc{}, stop: map[string]string{}, wake: make(chan struct{}, 1), write: make(chan struct{}, 1), changed: make(chan struct{})}
	all, e := en.List()
	if e != nil {
		return fail(e)
	}
	for _, j := range all {
		if !terminal(j.State) && j.State != "paused" && j.State != "queued" {
			j.State = "queued"
			j.Reason = "Neustart nach Unterbrechung"
			if e = en.save(&j); e != nil {
				return fail(e)
			}
		}
	}
	return en, nil
}
func (en *Engine) Close() error { en.wg.Wait(); return en.db.Close() }
func terminal(s string) bool {
	return s == "completed" || s == "review" || s == "cancelled" || s == "failed"
}
func (en *Engine) notify() {
	close(en.changed)
	en.changed = make(chan struct{})
	select {
	case en.wake <- struct{}{}:
	default:
	}
}
func (en *Engine) Changes() <-chan struct{} { en.mu.Lock(); defer en.mu.Unlock(); return en.changed }
func (en *Engine) Config() Config           { en.mu.Lock(); defer en.mu.Unlock(); return en.config }
func (en *Engine) Configure(c Config) error {
	en.mu.Lock()
	defer en.mu.Unlock()
	if e := c.validate(en.Bounds); e != nil {
		return e
	}
	if c.Roots != en.config.Roots {
		all, e := en.List()
		if e != nil {
			return e
		}
		for _, j := range all {
			if !terminal(j.State) {
				return fmt.Errorf("Zuerst laufende Aufträge beenden")
			}
		}
	}
	if _, e := en.db.Exec("INSERT OR REPLACE INTO config VALUES(1,?)", encode(c)); e != nil {
		return e
	}
	en.config = c
	en.notify()
	return nil
}
func (en *Engine) List() ([]Job, error) {
	rows, e := en.db.Query("SELECT data FROM jobs ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []Job{}
	for rows.Next() {
		var j Job
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &j); e != nil {
			return nil, e
		}
		list = append(list, j)
	}
	return list, rows.Err()
}
func (en *Engine) Get(id string) (Job, error) {
	var j Job
	var b []byte
	e := en.db.QueryRow("SELECT data FROM jobs WHERE id=?", id).Scan(&b)
	if e == nil {
		e = json.Unmarshal(b, &j)
	}
	return j, e
}
func writeJob(tx *sql.Tx, j *Job) error {
	j.Updated = time.Now().UnixMilli()
	_, e := tx.Exec("INSERT INTO jobs VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET state=excluded.state,data=excluded.data", j.ID, j.State, encode(j))
	if e == nil {
		_, e = tx.Exec("INSERT INTO events VALUES(?,?,?,?)", j.ID, j.State, j.Updated, j.Reason)
	}
	return e
}

// Caller holds mu while committing job transitions or user actions.
func (en *Engine) save(j *Job) error {
	tx, e := en.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = writeJob(tx, j); e != nil {
		return e
	}
	if e = tx.Commit(); e == nil {
		en.notify()
	}
	return e
}
func (en *Engine) persist(j *Job) error { en.mu.Lock(); defer en.mu.Unlock(); return en.save(j) }
func (en *Engine) stage(j *Job, state string) error {
	j.State = state
	log.Printf("%s %s %s", j.ID, state, j.Reason)
	return en.persist(j)
}
func (en *Engine) Submit(a, b string, movie bool) (string, error) {
	start := time.Now()
	c := en.Config()
	if e := storage.Safe(c.A, a); e != nil {
		return "", e
	}
	if e := storage.Safe(c.B, b); e != nil {
		return "", e
	}
	if !movie {
		for _, p := range []string{a, b} {
			if e := storage.RequireDir(p); e != nil {
				return "", e
			}
		}
	}
	aa, e := discovery.List(c.A, a)
	if e != nil {
		return "", e
	}
	bb, e := discovery.List(c.B, b)
	if e != nil {
		return "", e
	}
	pairs := discovery.Match(aa, bb, movie)
	en.mu.Lock()
	defer en.mu.Unlock()
	if c != en.config {
		return "", fmt.Errorf("Einstellungen geändert")
	}
	all, e := en.List()
	if e != nil {
		return "", e
	}
	batch := storage.ID()
	elapsed := time.Since(start).Milliseconds()
	tx, e := en.db.Begin()
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	for _, p := range pairs {
		j := Job{ID: storage.ID(), Batch: batch, State: "queued", Created: time.Now().UnixMilli(), Series: filepath.Base(a), Selected: a, Pair: p, Movie: movie, Times: map[string]int64{"discovery": elapsed}}
		if p.Reason != "" {
			j.State = "review"
			j.Reason = p.Reason
		}
		j.plan(c)
		if e = unique(j, all); e != nil {
			return "", e
		}
		if e = writeJob(tx, &j); e != nil {
			return "", e
		}
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	en.notify()
	return batch, nil
}
func (j *Job) plan(c Config) {
	if j.Pair.A == "" || j.Pair.B == "" {
		return
	}
	root := c.Series
	if j.Movie {
		root = c.Movies
	}
	j.Target = discovery.Destination(root, c.A, j.Selected, j.Pair.A, j.Movie)
	for i, p := range []string{j.Pair.A, j.Pair.B} {
		j.Files[i] = File{Path: p, Archive: filepath.Join(c.Archive, j.ID, []string{"video-source", "audio-source"}[i], filepath.Base(p))}
	}
	if !j.Movie {
		rel, _ := filepath.Rel(root, j.Target)
		j.Series = strings.Split(rel, string(filepath.Separator))[0]
	}
}
func unique(j Job, all []Job) error {
	for _, old := range all {
		if old.ID == j.ID || terminal(old.State) && !(old.State == "review" && old.Published) {
			continue
		}
		if (j.Pair.A != "" && old.Pair.A == j.Pair.A) || (j.Pair.B != "" && old.Pair.B == j.Pair.B) || (j.Target != "" && j.Target == old.Target) {
			return fmt.Errorf("Datei bereits in Auftrag %s", old.ID)
		}
	}
	return nil
}
func (en *Engine) probe(ctx context.Context, t media.Tool, p string, st storage.Stamp) (media.Source, error) {
	var b []byte
	var d media.Info
	if en.db.QueryRow("SELECT data FROM probes WHERE path=? AND stamp=?", p, string(encode(st))).Scan(&b) == nil && json.Unmarshal(b, &d) == nil {
		return media.Source{Path: p, Info: d}, nil
	}
	d, e := t.Probe(ctx, p)
	if e == nil {
		_, e = en.db.Exec("INSERT OR REPLACE INTO probes VALUES(?,?,?)", p, string(encode(st)), encode(d))
	}
	return media.Source{Path: p, Info: d}, e
}
func (en *Engine) Metadata(path string) (media.Info, error) {
	var b []byte
	var d media.Info
	e := en.db.QueryRow("SELECT data FROM probes WHERE path=?", path).Scan(&b)
	if e == nil {
		e = json.Unmarshal(b, &d)
	}
	return d, e
}
