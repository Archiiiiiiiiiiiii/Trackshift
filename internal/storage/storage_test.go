package storage

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func write(t *testing.T, p string) Stamp {
	t.Helper()
	if e := os.WriteFile(p, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Identify(p)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestSafety(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	st := write(t, a)
	write(t, b)
	if Safe(dir, filepath.Join(filepath.Dir(dir), "outside")) == nil || Safe(dir, "../etc") == nil {
		t.Fatal("traversal")
	}
	if e := os.Symlink(filepath.Dir(dir), filepath.Join(dir, "link")); e == nil {
		if Safe(dir, filepath.Join(dir, "link", "x")) == nil {
			t.Fatal("symlink")
		}
	} else {
		t.Log("symlink unavailable", e)
	}
	if Publish(a, b) == nil || Check(a, st) != nil {
		t.Fatal("replaced existing destination")
	}
	if Space(dir, math.MaxInt64) == nil {
		t.Fatal("insufficient space")
	}
	rec := func(Stamp) error { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	if Move(ctx, a, b, st, rec) == nil {
		t.Fatal("archive collision")
	}
	for _, cause := range []error{os.ErrPermission, syscall.ENOSPC} {
		if e := move(ctx, a, b, st, rec, func(string, string) error { return cause }); !errors.Is(e, cause) || Check(a, st) != nil {
			t.Fatal(e)
		}
	}
	cancel()
	if Move(ctx, a, b, st, rec) == nil {
		t.Fatal("ignored cancellation")
	}
	if e := os.WriteFile(a, []byte("external"), 0600); e != nil {
		t.Fatal(e)
	}
	if Remove(a, st) == nil {
		t.Fatal("changed file deleted")
	}
}
func TestCrossDevice(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	st := write(t, a)
	var dest Stamp
	cross := func(string, string) error { return syscall.EXDEV }
	ctx := context.Background()
	if e := move(ctx, a, b, st, func(s Stamp) error { dest = s; return nil }, cross); e != nil {
		t.Fatal(e)
	}
	if Check(b, dest) != nil || dest.Sample != st.Sample {
		t.Fatal("copy incorrect")
	}
	if _, e := os.Stat(a); !os.IsNotExist(e) {
		t.Fatal("original not moved")
	}
	n := 0
	e := move(ctx, b, a, dest, func(s Stamp) error {
		n++
		if n == 2 {
			return syscall.ENOSPC
		}
		return nil
	}, cross)
	if !errors.Is(e, syscall.ENOSPC) || Check(b, dest) != nil {
		t.Fatal("interrupted copy", e)
	}
}
