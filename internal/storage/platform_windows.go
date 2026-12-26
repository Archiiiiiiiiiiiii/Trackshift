package storage

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"syscall"
)

func available(p string) (int64, error) {
	v, e := windows.UTF16PtrFromString(p)
	if e != nil {
		return 0, e
	}
	var n uint64
	e = windows.GetDiskFreeSpaceEx(v, &n, nil, nil)
	return int64(n), e
}
func fileID(f *os.File, s os.FileInfo) string {
	var x windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &x) != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d-%d", x.VolumeSerialNumber, x.FileIndexHigh, x.FileIndexLow)
}
func renameExclusive(a, b string) error {
	x, e := windows.UTF16PtrFromString(a)
	if e != nil {
		return e
	}
	y, e := windows.UTF16PtrFromString(b)
	if e != nil {
		return e
	}
	e = windows.MoveFileEx(x, y, windows.MOVEFILE_WRITE_THROUGH)
	if errors.Is(e, windows.ERROR_NOT_SAME_DEVICE) {
		return syscall.EXDEV
	}
	return e
}
func syncDir(p string) error { return nil }
