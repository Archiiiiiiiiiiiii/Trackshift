package jobs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
	"trackshift/internal/discovery"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

func (en *Engine) Run(ctx context.Context) {
	en.wg.Add(1)
	go func() {
		defer en.wg.Done()
		for ctx.Err() == nil {
			en.dispatch(ctx)
			select {
			case <-ctx.Done():
				return
			case <-en.wake:
			}
		}
	}()
}
func (en *Engine) dispatch(parent context.Context) {
	en.mu.Lock()
	defer en.mu.Unlock()
	limit := en.config.Workers
	if en.config.Overlap {
		limit++
	}
	if len(en.active) >= limit {
		return
	}
	var analyzing int
	for id := range en.active {
		j, e := en.Get(id)
		if e != nil {
			return
		}
		if j.State == "probing" || j.State == "analyzing" {
			analyzing++
		}
	}
	if analyzing >= en.config.Workers {
		return
	}
	var id string
	if en.db.QueryRow("SELECT id FROM jobs WHERE state='queued' ORDER BY rowid LIMIT 1").Scan(&id) != nil {
		return
	}
	j, e := en.Get(id)
	if e != nil {
		return
	}
	j.Reason = ""
	j.State = "probing"
	if e = en.save(&j); e != nil {
		log.Println(e)
		return
	}
	ctx, cancel := context.WithCancel(parent)
	en.active[id] = cancel
	c := en.config
	en.wg.Add(1)
	go func() {
		defer en.wg.Done()
		defer cancel()
		err := en.process(ctx, &j, c)
		en.mu.Lock()
		defer en.mu.Unlock()
		delete(en.active, id)
		if err != nil {
			j.State = "review"
			j.Reason = err.Error()
			if ctx.Err() != nil {
				j.State = "queued"
				if state := en.stop[id]; state != "" {
					j.State = state
				}
				j.Reason = "Unterbrochen"
			}
		} else {
			j.State = "completed"
			j.Reason = ""
		}
		delete(en.stop, id)
		if e := en.save(&j); e != nil {
			log.Println("SQLite", e)
		}
		log.Println(j.ID, j.State, j.Reason)
	}()
}
func (j *Job) measure(phase string) func() {
	start := time.Now()
	return func() { j.Times[phase] += time.Since(start).Milliseconds() }
}
func (en *Engine) process(ctx context.Context, j *Job, c Config) error {
	root := c.Series
	if j.Movie {
		root = c.Movies
	}
	if e := storage.Safe(root, j.Target); e != nil {
		return e
	}
	for i, f := range j.Files {
		if e := storage.Safe([]string{c.A, c.B}[i], f.Path); e != nil {
			return e
		}
		if e := storage.Safe(c.Archive, f.Archive); e != nil {
			return e
		}
	}
	// Journaled publication may have succeeded immediately before a crash.
	if j.Published || j.Validated && j.Out.Size > 0 && storage.Check(j.Target, j.Out) == nil {
		if e := storage.Check(j.Target, j.Out); e != nil {
			return e
		}
		j.Published = true
		select {
		case en.write <- struct{}{}:
			defer func() { <-en.write }()
		case <-ctx.Done():
			return ctx.Err()
		}
		return en.archive(ctx, j, c)
	}
	if j.Part != "" {
		if e := storage.Safe(root, j.Part); e != nil {
			return e
		}
		if j.PartID != "" {
			if e := storage.Discard(j.Part, j.PartID); e != nil {
				return e
			}
		} else if j.Out.Size > 0 && storage.Check(j.Part, j.Out) == nil {
			if e := storage.Remove(j.Part, j.Out); e != nil {
				return e
			}
		}
		j.Part = ""
		j.PartID = ""
		j.Validated = false
		j.Out = storage.Stamp{}
	}
	t := media.Tool{Threads: c.Threads}
	var sources [2]media.Source
	end := j.measure("probe")
	for i := range j.Files {
		f := &j.Files[i]
		st, e := storage.Identify(f.Path)
		if e != nil {
			return e
		}
		if f.Original.Size != 0 && st != f.Original {
			return fmt.Errorf("Quelle geändert. Dateien neu auswählen")
		}
		f.Original = st
		s, e := en.probe(ctx, t, f.Path, st)
		if e != nil {
			return e
		}
		if e = s.Check(i == 1); e != nil {
			return e
		}
		sources[i] = s
	}
	end()
	a, b := sources[0], sources[1]
	if j.Files[0].Original.FileID != "" && j.Files[0].Original.FileID == j.Files[1].Original.FileID {
		return fmt.Errorf("Identische Quellen")
	}
	if a.Video.Width*a.Video.Height <= b.Video.Width*b.Video.Height {
		j.Warning = "Quelle A hat keine höhere Auflösung. Rollen bleiben unverändert"
	}
	if a.Video.Width*a.Video.Height < b.Video.Width*b.Video.Height && !j.Manual {
		return fmt.Errorf("Auflösung von A kleiner als B. Zuordnung bestätigen")
	}
	if _, e := os.Lstat(j.Target); e == nil {
		all, e := en.List()
		if e != nil {
			return e
		}
		for _, old := range all {
			if old.State == "completed" && old.Target == j.Target && old.Files[0].Path == a.Path && old.Files[1].Path == b.Path && old.Files[0].Original == j.Files[0].Original && old.Files[1].Original == j.Files[1].Original && storage.Check(old.Target, old.Out) == nil {
				if _, e = t.Validate(ctx, a, b, old.Result, j.Target); e != nil {
					return e
				}
				j.Skipped = true
				j.Result = old.Result
				j.Out = old.Out
				return nil
			}
		}
		return fmt.Errorf("Ziel existiert. Vor einem neuen Versuch manuell prüfen und verschieben")
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	j.Profile = profile(a, b)
	if e := en.stage(j, "analyzing"); e != nil {
		return e
	}
	hints := en.hint(*j)
	if j.Result.OK() {
		hints = append([]int64{j.Result.Offset}, hints...)
	}
	var marks []int64
	for _, m := range j.Marks {
		if m.A < 0 || m.B < 0 || m.A >= a.Length || m.B >= b.Length {
			return fmt.Errorf("Marke außerhalb des Videos")
		}
		marks = append(marks, m.A-m.B)
	}
	if len(marks) > 0 {
		slices.Sort(marks)
		hints = append([]int64{marks[len(marks)/2]}, hints...)
	}
	end = j.measure("analysis")
	limited, cancel := context.WithTimeout(ctx, time.Duration(c.Limits.Seconds)*time.Second)
	r, e := t.Analyze(limited, a, b, c.Limits, hints)
	cancel()
	end()
	j.Result = r
	if e != nil {
		return fmt.Errorf("Analyse gestoppt %w", e)
	}
	if !r.OK() && !(r.Class == "drift" && j.Mode != "") {
		if e = en.learn(*j, false); e != nil {
			return e
		}
		return errors.New(r.Reason)
	}
	if len(marks) > 0 {
		target := marks[len(marks)/2]
		if !r.OK() {
			return errors.New("Manuelle Marken zeigen keinen konstanten Versatz")
		}
		for _, x := range marks {
			if x-target > 20000 || target-x > 20000 {
				return errors.New("Marken widersprechen einander")
			}
		}
		for _, p := range r.Points {
			if p.Offset-target > 20000 || target-p.Offset > 20000 {
				return errors.New("Marken und Bildmessung widersprechen einander")
			}
		}
		j.Result.Offset = target
		j.Result.Residual = 0
		for _, p := range r.Points {
			j.Result.Residual = max(j.Result.Residual, p.Offset-target, target-p.Offset)
		}
	}
	if e = en.stage(j, "ready"); e != nil {
		return e
	}
	select {
	case en.write <- struct{}{}:
		defer func() { <-en.write }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if e = storage.MkParent(root, j.Target); e != nil {
		return e
	}
	if e = storage.Space(filepath.Dir(j.Target), j.Files[0].Original.Size+j.Files[1].Original.Size+16<<20); e != nil {
		return e
	}
	j.Part = filepath.Join(filepath.Dir(j.Target), ".trackshift-"+storage.ID()+".partial")
	if e = en.stage(j, "processing"); e != nil {
		return e
	}
	end = j.measure("mux")
	e = t.MuxTracked(ctx, a, b, j.Result, j.Mode, j.Part, func(f *os.File) error {
		id, err := storage.Owner(f)
		if err != nil {
			return err
		}
		j.PartID = id
		return en.persist(j)
	})
	defer func() {
		if !j.Published && j.PartID != "" && j.Part != "" {
			if err := storage.Discard(j.Part, j.PartID); err == nil {
				j.PartID = ""
				j.Part = ""
			} else {
				log.Println(err)
			}
		}
	}()
	end()
	if e != nil {
		return e
	}
	if j.Out, e = storage.Identify(j.Part); e != nil {
		return e
	}
	if j.PartID != "" && j.PartID != j.Out.FileID {
		return errors.New("Staging-Datei ersetzt")
	}
	if e = en.stage(j, "validating"); e != nil {
		return e
	}
	end = j.measure("validation")
	_, e = t.Validate(ctx, a, b, j.Result, j.Part)
	end()
	if e != nil {
		return e
	}
	for _, f := range j.Files {
		if e = storage.Check(f.Path, f.Original); e != nil {
			return e
		}
	}
	if e = storage.Check(j.Part, j.Out); e != nil {
		return e
	}
	j.Validated = true
	if e = en.stage(j, "publishing"); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = storage.Publish(j.Part, j.Target); e != nil {
		return e
	}
	j.Published = true
	j.Part = ""
	if e = storage.Check(j.Target, j.Out); e != nil {
		return e
	}
	if e = en.learn(*j, true); e != nil {
		return e
	}
	return en.archive(ctx, j, c)
}
func (en *Engine) archive(ctx context.Context, j *Job, c Config) error {
	if e := en.stage(j, "archiving"); e != nil {
		return e
	}
	defer j.measure("archive")()
	for i := range j.Files {
		f := &j.Files[i]
		if e := storage.Check(j.Target, j.Out); e != nil {
			return e
		}
		if f.Stored.Size > 0 && storage.Check(f.Archive, f.Stored) == nil {
			if _, e := os.Lstat(f.Path); errors.Is(e, os.ErrNotExist) {
				f.Status = "archived"
				continue
			}
			return fmt.Errorf("Original und Archivkopie vorhanden. Vor Fortsetzung manuell prüfen")
		}
		if e := storage.MkParent(c.Archive, f.Archive); e != nil {
			return e
		}
		e := storage.Move(ctx, f.Path, f.Archive, f.Original, func(st storage.Stamp) error {
			f.Stored = st
			f.Status = "moving"
			return en.persist(j)
		})
		if e != nil {
			return e
		}
		f.Status = "archived"
		if e = en.persist(j); e != nil {
			return e
		}
	}
	return nil
}

type Request struct {
	ID, Action, A, B, Confirm string
	Marks                     []Mark
	Index                     int
}

func (en *Engine) Action(r Request) error {
	en.mu.Lock()
	defer en.mu.Unlock()
	j, e := en.Get(r.ID)
	if e != nil {
		return e
	}
	if cancel := en.active[j.ID]; cancel != nil {
		if j.State == "publishing" || j.State == "archiving" {
			return errors.New("Sicheren Abschluss abwarten")
		}
		if r.Action == "pause" || r.Action == "cancel" {
			en.stop[j.ID] = map[string]string{"pause": "paused", "cancel": "cancelled"}[r.Action]
			cancel()
			return nil
		}
		return errors.New("Auftrag aktiv")
	}
	switch r.Action {
	case "pause":
		if j.State != "queued" {
			return errors.New("Nicht in Warteschlange")
		}
		j.State = "paused"
	case "cancel":
		if j.Published || j.State == "completed" {
			return errors.New("Bereits veröffentlicht")
		}
		j.State = "cancelled"
	case "resume", "retry", "pair", "marks", "tempo", "pitch":
		if j.State == "completed" || j.State == "queued" {
			return errors.New("Nicht wiederholbar")
		}
		if j.Published && r.Action != "retry" {
			return errors.New("Nur Archivierung fortsetzen")
		}
		if r.Action == "pair" {
			for i, p := range []string{r.A, r.B} {
				if !discovery.Media(p) {
					return errors.New("Videoformat nicht unterstützt")
				}
				if e = storage.Safe([]string{en.config.A, en.config.B}[i], p); e != nil {
					return e
				}
				if _, e = storage.Identify(p); e != nil {
					return e
				}
			}
			j.Pair.A = r.A
			j.Pair.B = r.B
			j.Result = media.Result{}
			j.Validated = false
			j.Warning = ""
			j.Manual = true
			j.Marks = nil
			j.Mode = ""
			j.Selected = r.A
			if !j.Movie {
				j.Selected = filepath.Dir(r.A)
			}
			j.plan(en.config)
		}
		if j.Pair.A == "" || j.Pair.B == "" || j.Pair.Reason != "" && !j.Manual {
			return errors.New("Zuerst Dateien zuordnen")
		}
		if r.Action == "marks" {
			if len(r.Marks) < 1 || len(r.Marks) > 20 {
				return errors.New("1–20 Marken erforderlich")
			}
			j.Marks = r.Marks
			j.Manual = true
			j.Mode = ""
		}
		if r.Action == "tempo" || r.Action == "pitch" {
			if j.Result.Class != "drift" || r.Confirm != j.ID {
				return errors.New("Drift-Korrektur nicht bestätigt")
			}
			j.Mode = r.Action
			j.Marks = nil
		}
		all, e := en.List()
		if e != nil {
			return e
		}
		if e = unique(j, all); e != nil {
			return e
		}
		j.State = "queued"
		j.Reason = ""
	default:
		return errors.New("Unbekannte Aktion")
	}
	return en.save(&j)
}
