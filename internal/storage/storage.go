package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func ID() string { return fmt.Sprintf("%x", rand.Text()[:16]) }
func Inside(root, p string) bool {
	rel, e := filepath.Rel(root, p)
	return e == nil && filepath.IsLocal(rel)
}

// Reject links even if they currently resolve inside the root. Also check
// intermediate components of not-yet-created output directories.
func Safe(root, path string) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) || filepath.Clean(path) != path || !Inside(root, path) {
		return fmt.Errorf("Pfad außerhalb des erlaubten Bereichs %q", path)
	}
	for p := path; ; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("Symbolischer Link gesperrt %s", p)
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	return nil
}
func RequireDir(path string) error {
	if e := Safe(path, path); e != nil {
		return e
	}
	s, e := os.Stat(path)
	if e != nil {
		return e
	}
	if !s.IsDir() {
		return fmt.Errorf("Kein Verzeichnis %s", path)
	}
	return nil
}
func MkParent(root, path string) error {
	if e := Safe(root, path); e != nil {
		return e
	}
	d, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer d.Close()
	rel, e := filepath.Rel(root, filepath.Dir(path))
	if e != nil {
		return e
	}
	if e = d.MkdirAll(rel, 0750); e != nil {
		return e
	}
	return Safe(root, path)
}

type Stamp struct {
	Size, Modified int64
	Sample, FileID string
}

func Identify(p string) (Stamp, error) {
	if e := Safe(filepath.Dir(p), p); e != nil {
		return Stamp{}, e
	}
	st, e := os.Lstat(p)
	if e != nil {
		return Stamp{}, e
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return Stamp{}, fmt.Errorf("Keine reguläre, nichtleere Datei %s", p)
	}
	f, e := os.Open(p)
	if e != nil {
		return Stamp{}, e
	}
	defer f.Close()
	h := sha256.New()
	for _, off := range []int64{0, st.Size() / 2, max(0, st.Size()-32768)} {
		if _, e = io.Copy(h, io.NewSectionReader(f, off, 32768)); e != nil {
			return Stamp{}, e
		}
	}
	s, e := f.Stat()
	if e != nil {
		return Stamp{}, e
	}
	if !os.SameFile(st, s) || st.Size() != s.Size() || !st.ModTime().Equal(s.ModTime()) {
		return Stamp{}, fmt.Errorf("Datei während Prüfung geändert")
	}
	return Stamp{s.Size(), s.ModTime().UnixNano(), fmt.Sprintf("%x", h.Sum(nil)), fileID(f, s)}, nil
}
func Check(p string, want Stamp) error {
	got, e := Identify(p)
	if e != nil {
		return e
	}
	if want != got {
		return fmt.Errorf("Datei geändert oder ersetzt %s", p)
	}
	return nil
}
func Space(path string, need int64) error {
	n, e := available(path)
	if e != nil {
		return e
	}
	if n < need || need <= 0 {
		return fmt.Errorf("Zu wenig Speicherplatz. Frei %d, benötigt %d Bytes", n, need)
	}
	return nil
}
func Publish(from, to string) error {
	if filepath.Dir(from) != filepath.Dir(to) {
		return fmt.Errorf("Ziel liegt außerhalb des Staging-Verzeichnisses")
	}
	f, e := os.OpenFile(from, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	e = f.Sync()
	f.Close()
	if e != nil {
		return e
	}
	if e = renameExclusive(from, to); e != nil {
		return e
	}
	return syncDir(filepath.Dir(to))
}

type reader struct {
	ctx context.Context
	r   io.Reader
}

func (c reader) Read(b []byte) (int, error) {
	if e := c.ctx.Err(); e != nil {
		return 0, e
	}
	return c.r.Read(b)
}
func hashFile(ctx context.Context, p string) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, reader{ctx, f})
	return fmt.Sprintf("%x", h.Sum(nil)), e
}

// Move persists the expected destination identity BEFORE the irreversible step.
// A crash can leave two verified copies, never an unverified deletion.
func Move(ctx context.Context, from, to string, want Stamp, record func(Stamp) error) error {
	return move(ctx, from, to, want, record, renameExclusive)
}
func move(ctx context.Context, from, to string, want Stamp, record func(Stamp) error, rename func(string, string) error) error {
	if e := Check(from, want); e != nil {
		return e
	}
	if e := Safe(filepath.Dir(to), to); e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := record(want); e != nil {
		return e
	}
	e := rename(from, to)
	if e == nil {
		if e = syncDir(filepath.Dir(to)); e != nil {
			return e
		}
		if e = syncDir(filepath.Dir(from)); e != nil {
			return e
		}
		return Check(to, want)
	}
	if !errors.Is(e, syscall.EXDEV) {
		return e
	}
	if e = Space(filepath.Dir(to), want.Size+1048576); e != nil {
		return e
	}
	s, e := os.Open(from)
	if e != nil {
		return e
	}
	defer s.Close()
	tmp := filepath.Join(filepath.Dir(to), ".trackshift-"+ID()+".partial")
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	owned, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	defer func() {
		f.Close()
		if st, err := os.Lstat(tmp); err == nil && os.SameFile(owned, st) {
			os.Remove(tmp)
		}
	}()
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), reader{ctx, s})
	s.Close()
	if e != nil {
		return e
	}
	if n != want.Size {
		return fmt.Errorf("Kopierlänge falsch")
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	tm := time.Unix(0, want.Modified)
	if e = os.Chtimes(tmp, tm, tm); e != nil {
		return e
	}
	digest, e := hashFile(ctx, tmp)
	if e != nil {
		return e
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return fmt.Errorf("Kopierprüfung fehlgeschlagen")
	}
	stamp, e := Identify(tmp)
	if e != nil {
		return e
	}
	if stamp.Sample != want.Sample || stamp.Size != want.Size {
		return fmt.Errorf("Archivkopie abweichend")
	}
	if e = record(stamp); e != nil {
		return e
	}
	if e = Check(from, want); e != nil {
		return e
	}
	if e = Publish(tmp, to); e != nil {
		return e
	}
	if e = Check(to, stamp); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return Remove(from, want)
}
func Remove(path string, want Stamp) error {
	if e := Check(path, want); e != nil {
		return e
	}
	d, e := os.OpenRoot(filepath.Dir(path))
	if e != nil {
		return e
	}
	defer d.Close()
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
		return os.ErrInvalid
	}
	if e = d.Remove(name); e != nil {
		return e
	}
	return syncDir(filepath.Dir(path))
}
func Owner(f *os.File) (string, error) {
	st, e := f.Stat()
	if e != nil {
		return "", e
	}
	return fileID(f, st), nil
}
func Discard(path, id string) error {
	if id == "" || !strings.HasPrefix(filepath.Base(path), ".trackshift-") || filepath.Ext(path) != ".partial" {
		return os.ErrInvalid
	}
	if e := Safe(filepath.Dir(path), path); e != nil {
		return e
	}
	s, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !s.Mode().IsRegular() {
		return os.ErrInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	actual, e := Owner(f)
	f.Close()
	if e != nil {
		return e
	}
	if id != actual {
		return fmt.Errorf("Fremde Datei an Staging-Pfad")
	}
	return os.Remove(path)
}
