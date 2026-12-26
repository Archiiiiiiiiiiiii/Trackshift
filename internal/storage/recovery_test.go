package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscardOnlyOwned(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, ".trackshift-a.partial")
	b := filepath.Join(dir, ".trackshift-b.partial")
	expected := write(t, a)
	unrelated := write(t, b)
	if Discard(b, expected.FileID) == nil || Check(b, unrelated) != nil {
		t.Fatal("unrelated file deleted")
	}
	if e := Discard(a, expected.FileID); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(a); !os.IsNotExist(e) {
		t.Fatal("owned staging not removed")
	}
}
