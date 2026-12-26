package jobs

import (
	"context"
	"path/filepath"
	"testing"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

func TestPairingAndChange(t *testing.T) {
	en, r, _ := setup(t)
	defer en.Close()
	a := filepath.Join(r.A, "Example.S01E01.mkv")
	b := filepath.Join(r.B, "Example.S01E02.mkv")
	original := put(t, a)
	put(t, b)
	if _, e := en.Submit(r.A, r.B, false); e != nil {
		t.Fatal(e)
	}
	all, _ := en.List()
	if len(all) != 2 || all[0].State != "review" {
		t.Fatal("missing counterpart")
	}
	if e := en.Action(Request{ID: all[0].ID, Action: "pair", A: a, B: b}); e != nil {
		t.Fatal(e)
	}
	j, _ := en.Get(all[0].ID)
	if j.State != "queued" || j.Pair.A != a || !j.Manual {
		t.Fatal(j.State)
	}
	if e := en.Action(Request{ID: j.ID, Action: "cancel"}); e != nil {
		t.Fatal(e)
	}
	j, _ = en.Get(j.ID)
	if j.State != "cancelled" {
		t.Fatal(j.State)
	}
	j.Files[0].Original = original
	j.Files[0].Original.Modified++
	if e := en.process(context.Background(), &j, en.Config()); e == nil {
		t.Fatal("accepted changed file")
	}
	if storage.Check(a, original) != nil {
		t.Fatal("changed original removed")
	}
	j.State = "review"
	j.Result = media.Result{Class: "drift", Ratio: 1.04}
	if e := en.save(&j); e != nil {
		t.Fatal(e)
	}
	if e := en.Action(Request{ID: j.ID, Action: "tempo"}); e == nil {
		t.Fatal("approval missing")
	}
}
