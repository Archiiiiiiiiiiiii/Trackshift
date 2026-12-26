package storage

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"syscall"
)

func available(p string) (int64, error) {
	var s unix.Statfs_t
	e := unix.Statfs(p, &s)
	return int64(s.Bavail) * int64(s.Bsize), e
}
func fileID(f *os.File, s os.FileInfo) string {
	x := s.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d-%d", x.Dev, x.Ino)
}
func renameExclusive(a, b string) error {
	e := unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_NOREPLACE)
	if e == unix.EINVAL || e == unix.ENOSYS || e == unix.EOPNOTSUPP {
		if e = os.Link(a, b); e != nil {
			return e
		}
		return os.Remove(a)
	}
	return e
}
func syncDir(p string) error {
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
