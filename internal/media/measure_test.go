package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMeasurements(t *testing.T) {
	if os.Getenv("TRACKSHIFT_BENCH") != "1" {
		t.Skip("TRACKSHIFT_BENCH=1")
	}
	dir := t.TempDir()
	a := fixtureFile(t, dir, "a", fixture{})
	b := fixtureFile(t, dir, "b", fixture{delay: 2420000, fps: 50})
	aligned := fixtureFile(t, dir, "zero", fixture{})
	tool := Tool{2}
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		source Source
		hints  []int64
	}{
		{"aligned", aligned, nil}, {"search", b, nil}, {"history", b, []int64{2420000}},
	} {
		start := time.Now()
		r, e := tool.Analyze(ctx, a, tc.source, Limits{48, 30, 150}, tc.hints)
		t.Logf("%s analysis=%v windows=%d sampled=%.2fs offset=%d", tc.name, time.Since(start), r.Windows, float64(r.Decoded)/1e6, r.Offset)
		if e != nil || !r.OK() {
			t.Fatalf("%v %+v", e, r)
		}
		if tc.name != "aligned" {
			continue
		}
		for _, mode := range []string{"direct", "trackshift"} {
			path := filepath.Join(dir, mode+".mkv")
			start = time.Now()
			if mode == "direct" {
				buf, err := exec.Command("ffmpeg", "-v", "error", "-i", a.Path, "-i", aligned.Path, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy", "-metadata:s:a:0", "language=deu", path).CombinedOutput()
				if err != nil {
					t.Fatal(err, string(buf))
				}
			} else if e = tool.Mux(ctx, a, aligned, r, "", path); e != nil {
				t.Fatal(e)
			}
			elapsed := time.Since(start)
			st, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s mux=%v bytes=%d throughput=%.2f MiB/s", mode, elapsed, st.Size(), float64(st.Size())/1048576/elapsed.Seconds())
			if mode == "trackshift" {
				start = time.Now()
				if _, e = tool.Validate(ctx, a, aligned, r, path); e != nil {
					t.Fatal(e)
				}
				t.Log("validation", time.Since(start))
			}
		}
	}
}
func TestPreview(t *testing.T) {
	if testing.Short() {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	a := fixtureFile(t, dir, "a", fixture{origin: 3 * S})
	ctx := context.Background()
	tool := Tool{2}
	for _, d := range []int{-1, 0, 1} {
		pts, jpeg, e := tool.Preview(ctx, a, S, d)
		if e != nil || pts != S+int64(d)*40000 || len(jpeg) < 1000 {
			t.Fatal(d, pts, len(jpeg), e)
		}
	}
	pos, e := tool.Nearby(ctx, a, a, S, 2*S)
	if e != nil || pos != S {
		t.Fatal(pos, e)
	}
}
