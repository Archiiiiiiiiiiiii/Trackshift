package media

import (
	"context"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
)

// Keep seeks possible, but never let a child re-resolve a user-controlled path.
func openPinned(path string, flags int, mode uint64) (*os.File, error) {
	fd, e := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC | unix.O_NONBLOCK), Mode: mode, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if e != nil {
		return nil, &os.PathError{Op: "openat2", Path: path, Err: e}
	}
	f := os.NewFile(uintptr(fd), path)
	s, e := f.Stat()
	if e != nil || !s.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("Keine reguläre Datei %q", path)
	}
	return f, nil
}
func pinInputs(c *exec.Cmd, bin string) error {
	for i := 1; i < len(c.Args); i++ {
		if c.Args[i-1] != "-i" && !(bin == "ffprobe" && i == len(c.Args)-1) {
			continue
		}
		f, e := openPinned(c.Args[i], unix.O_RDONLY, 0)
		if e != nil {
			return e
		}
		c.Args[i] = fmt.Sprintf("/proc/self/fd/%d", 3+len(c.ExtraFiles))
		c.ExtraFiles = append(c.ExtraFiles, f)
	}
	return nil
}
func writeContainer(ctx context.Context, args []string, out string, track func(*os.File) error) error {
	f, e := openPinned(out, unix.O_CREAT|unix.O_EXCL|unix.O_RDWR, 0640)
	if e != nil {
		return e
	}
	defer f.Close()
	if track != nil {
		if e = track(f); e != nil {
			return e
		}
	}
	// Only the freshly created descriptor is writable. FFmpeg sees it as existing.
	for i, s := range args {
		if s == "-n" {
			args[i] = "-y"
		}
	}
	args[len(args)-1] = "/proc/self/fd/3"
	if _, _, e = runWithFile(ctx, "ffmpeg", args, 65536, f); e != nil {
		return e
	}
	return germanTrack(f)
}
