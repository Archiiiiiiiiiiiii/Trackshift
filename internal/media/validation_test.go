package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTrackSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	a := fixtureFile(t, dir, "a", fixture{})
	ctx := context.Background()
	tool := Tool{2}
	for _, tc := range []struct {
		name string
		maps []string
		ok   bool
	}{
		{"missing", nil, false}, {"multi", []string{"-map", "0:a", "-map", "0:a"}, false}, {"one", []string{"-map", "0:a"}, true},
	} {
		p := filepath.Join(dir, tc.name+".mkv")
		args := append([]string{"-v", "error", "-i", a.Path, "-map", "0:v"}, tc.maps...)
		args = append(args, "-c", "copy", p)
		if e := exec.Command("ffmpeg", args...).Run(); e != nil {
			t.Fatal(e)
		}
		d, e := tool.Probe(ctx, p)
		if e != nil || (d.Check(true) == nil) != tc.ok {
			t.Fatal(tc.name, e)
		}
	}
	srt := filepath.Join(dir, "sample.srt")
	if e := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello\n"), 0600); e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(dir, "extras.mkv")
	buf, e := exec.Command("ffmpeg", "-v", "error", "-i", a.Path, "-i", srt, "-map", "0:a", "-map", "1:s", "-map", "0:v", "-c", "copy", "-attach", srt, "-metadata:s:t", "mimetype=text/plain", dest).CombinedOutput()
	if e != nil {
		t.Fatal(e, string(buf))
	}
	d, e := tool.Probe(ctx, dest)
	if e != nil || d.Streams != 4 || d.Video.Index != 2 {
		t.Fatal(d.Streams, e)
	}
	b := Source{dest, d}
	r := runFixture(t, dir, b, b, 0, "ok", nil, "")
	r.Offset = 500000
	if _, e = tool.Validate(ctx, b, b, r, filepath.Join(dir, "result.mkv")); e == nil {
		t.Fatal("wrong timing accepted")
	}
	if _, e = tool.Validate(ctx, b, b, r, dest); e == nil {
		t.Fatal("extra streams accepted")
	}
}
