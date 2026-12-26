package storage

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestActualCrossDevice(t *testing.T) {
	dir := t.TempDir()
	dest, e := os.MkdirTemp("/dev/shm", "trackshift-test-")
	if e != nil {
		t.Skip("no writable /dev/shm")
	}
	defer os.Remove(dest)
	a, _ := os.Stat(dir)
	b, _ := os.Stat(dest)
	if a.Sys().(*syscall.Stat_t).Dev == b.Sys().(*syscall.Stat_t).Dev {
		t.Skip("single device")
	}
	from := filepath.Join(dir, "input.mkv")
	to := filepath.Join(dest, "archived.mkv")
	original := write(t, from)
	var archived Stamp
	if e = Move(context.Background(), from, to, original, func(s Stamp) error { archived = s; return nil }); e != nil {
		t.Fatal(e)
	}
	if original.FileID == archived.FileID || original.Sample != archived.Sample {
		t.Fatal("not a verified copy")
	}
	if _, e = os.Stat(from); !os.IsNotExist(e) {
		t.Fatal("source retained")
	}
	if e = Remove(to, archived); e != nil {
		t.Fatal(e)
	}
}
