package media

import (
	"context"
	"os"
	"os/exec"
)

func pinInputs(c *exec.Cmd, bin string) error { return nil }
func writeContainer(ctx context.Context, args []string, out string, track func(*os.File) error) error {
	if _, _, e := run(ctx, "ffmpeg", args, 65536); e != nil {
		return e
	}
	f, e := os.OpenFile(out, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	if track != nil {
		if e = track(f); e != nil {
			return e
		}
	}
	return germanTrack(f)
}
