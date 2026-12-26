package jobs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"trackshift/internal/discovery"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

func setup(t *testing.T) (*Engine, Roots, string) {
	t.Helper()
	r := Roots{t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()}
	p := filepath.Join(t.TempDir(), "state.db")
	en, e := Open(p, r)
	if e != nil {
		t.Fatal(e)
	}
	return en, r, p
}
func TestLearning(t *testing.T) {
	en, _, _ := setup(t)
	defer en.Close()
	j := Job{Series: "Serie", Profile: "x", Pair: discovery.Pair{Key: "S01E01"}}
	train := func(off int64, ok bool) {
		j.ID = storage.ID()
		j.Result = media.Result{Offset: off, Tried: []int64{off}}
		if e := en.learn(j, ok); e != nil {
			t.Fatal(e)
		}
	}
	train(2420000, true)
	if len(en.hint(j)) > 0 {
		t.Fatal("single observation")
	}
	for range 4 {
		train(2420000, true)
	}
	train(-1200000, true)
	if h := en.hint(j); len(h) != 1 || h[0] != 2420000 {
		t.Fatal(h)
	}
	for range 5 {
		train(2420000, false)
	}
	if len(en.hint(j)) > 0 {
		t.Fatal("failed hypotheses")
	}
	for range 5 {
		train(500000, true)
	}
	if h := en.hint(j); len(h) != 1 || h[0] != 500000 {
		t.Fatal(h)
	}
	if e := en.Reset(); e != nil || len(en.hint(j)) > 0 {
		t.Fatal("reset", e)
	}
}
func put(t *testing.T, path string) storage.Stamp {
	if e := os.WriteFile(path, []byte("sample"), 0600); e != nil {
		t.Fatal(e)
	}
	st, e := storage.Identify(path)
	if e != nil {
		t.Fatal(e)
	}
	return st
}
func TestRecovery(t *testing.T) {
	en, r, p := setup(t)
	a := filepath.Join(r.A, "S01E01.mkv")
	b := filepath.Join(r.B, "1x01.mkv")
	sa, sb := put(t, a), put(t, b)
	if _, e := en.Submit(r.A, r.A, false); e == nil {
		t.Fatal("same selection")
	}
	if _, e := en.Submit(r.A, filepath.Join(r.B, "none"), false); e == nil {
		t.Fatal("missing directory")
	}
	if _, e := en.Submit(r.A, r.B, false); e != nil {
		t.Fatal(e)
	}
	if _, e := en.Submit(r.A, r.B, false); e == nil {
		t.Fatal("duplicate job")
	}
	all, _ := en.List()
	j := all[0]
	if e := en.Action(Request{ID: j.ID, Action: "pause"}); e != nil {
		t.Fatal(e)
	}
	if e := en.Action(Request{ID: j.ID, Action: "resume"}); e != nil {
		t.Fatal(e)
	}
	j.State = "archiving"
	j.Published = true
	j.Out = put(t, j.Target)
	j.Files[0].Original = sa
	j.Files[1].Original = sb
	j.Files[0].Stored = sa
	if e := storage.MkParent(r.Archive, j.Files[0].Archive); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(a, j.Files[0].Archive); e != nil {
		t.Fatal(e)
	}
	if e := en.save(&j); e != nil {
		t.Fatal(e)
	}
	en.Close()
	en, e := Open(p, r)
	if e != nil {
		t.Fatal(e)
	}
	defer en.Close()
	j, _ = en.Get(j.ID)
	if j.State != "queued" {
		t.Fatal("not recovered")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	en.Run(ctx)
	waitJob(t, en, j.ID, "completed")
	foreign := filepath.Join(filepath.Dir(j.Files[0].Archive), "other.txt")
	st := put(t, foreign)
	if en.Manage(ctx, Request{ID: j.ID, Action: "delete", Index: 0}) == nil {
		t.Fatal("unapproved delete")
	}
	if e = en.Manage(ctx, Request{ID: j.ID, Action: "restore", Index: 0}); e != nil || storage.Check(a, sa) != nil {
		t.Fatal(e)
	}
	if e = os.Remove(j.Files[1].Archive); e != nil {
		t.Fatal(e)
	}
	if e = en.Manage(ctx, Request{ID: j.ID, Action: "reconcile", Index: -1}); e != nil {
		t.Fatal(e)
	}
	j, _ = en.Get(j.ID)
	if j.Files[1].Status != "missing" || storage.Check(foreign, st) != nil {
		t.Fatal(j)
	}
}
func waitJob(t *testing.T, en *Engine, id, state string) Job {
	t.Helper()
	deadline := time.After(35 * time.Second)
	for {
		ch := en.Changes()
		j, e := en.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if j.State == state {
			return j
		}
		if terminal(j.State) {
			t.Fatalf("expected %s, got %s %s", state, j.State, j.Reason)
		}
		select {
		case <-ch:
		case <-deadline:
			t.Fatal("timeout", j.State)
		}
	}
}
func makeVideos(t *testing.T, r Roots, n int) {
	for i, dir := range []string{r.A, r.B} {
		res := []string{"480x270", "320x180"}[i]
		p := filepath.Join(dir, fmt.Sprintf("Test.S01E%02d.mkv", n))
		args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=480x270:d=18:r=25", "-f", "lavfi", "-i", "sine=f=512:d=18", "-vf", "scale=" + strings.Replace(res, "x", ":", 1), "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-c:a", "aac", p}
		if buf, e := exec.Command("ffmpeg", args...).CombinedOutput(); e != nil {
			t.Fatal(e, string(buf))
		}
	}
}
func TestPipeline(t *testing.T) {
	if testing.Short() {
		t.Skip("requires ffmpeg")
	}
	en, r, p := setup(t)
	makeVideos(t, r, 1)
	if _, e := en.Submit(r.A, r.B, false); e != nil {
		t.Fatal(e)
	}
	all, _ := en.List()
	j := all[0]
	j.State = "processing"
	if e := en.save(&j); e != nil {
		t.Fatal(e)
	}
	en.Close()
	en, e := Open(p, r)
	if e != nil {
		t.Fatal(e)
	}
	defer en.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	en.Run(ctx)
	j = waitJob(t, en, j.ID, "completed")
	t.Log("ms", j.Times)
	if !j.Published || j.Files[0].Status != "archived" || j.Files[1].Status != "archived" {
		t.Fatal(j)
	}
	if e = en.Manage(ctx, Request{ID: j.ID, Action: "restore", Index: -1}); e != nil {
		t.Fatal(e)
	}
	if _, e = en.Submit(r.A, r.B, false); e != nil {
		t.Fatal(e)
	}
	all, _ = en.List()
	if !waitJob(t, en, all[0].ID, "completed").Skipped {
		t.Fatal("duplicate output")
	}
	if _, e = en.Submit(j.Pair.A, j.Pair.B, true); e != nil {
		t.Fatal(e)
	}
	all, _ = en.List()
	film := waitJob(t, en, all[0].ID, "completed")
	if !storage.Inside(r.Movies, film.Target) {
		t.Fatal("movie destination")
	}
	if e = en.Manage(ctx, Request{ID: film.ID, Action: "deleteBatch", Confirm: film.Batch, Index: -1}); e != nil {
		t.Fatal(e)
	}
	for _, f := range film.Files {
		if _, e = os.Stat(f.Archive); !os.IsNotExist(e) {
			t.Fatal("still archived")
		}
	}
}
