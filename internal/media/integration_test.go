package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	delay, origin, audio int64
	fps                  int
	filter, kind         string
}

func fixtureFile(t *testing.T, dir, name string, f fixture) Source {
	t.Helper()
	path := filepath.Join(dir, name+".mkv")
	fps := f.fps
	if fps == 0 {
		fps = 25
	}
	if f.filter == "" {
		f.filter = "null"
	}
	// The full-size pattern changes continuously, with a different spatial layout
	// every 200 ms. Inputs share a clock, not a decoded reference or a fingerprint.
	args := []string{"-v", "error", "-f", "rawvideo", "-pix_fmt", "gray", "-s", "192x108", "-r", fmt.Sprint(fps), "-i", "pipe:0",
		"-itsoffset", Seconds(f.audio), "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='if(between(t,%s,%s),0.7,0)':s=48000:d=16", Seconds(8*S-f.delay-f.audio), Seconds(8*S-f.delay-f.audio+10000)),
		"-map", "0:v", "-map", "1:a", "-vf", f.filter, "-fps_mode", "passthrough", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-crf", "20", "-g", fmt.Sprint(fps), "-c:a", "pcm_s16le", "-output_ts_offset", Seconds(f.origin), "-y", path}
	c := exec.Command("ffmpeg", args...)
	w, e := c.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	var errlog bytes.Buffer
	c.Stderr = &errlog
	if e = c.Start(); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 192*108)
	for i := range fps * 16 {
		pos := int64(i) * S / int64(fps)
		ts := pos + f.delay
		switch f.kind {
		case "static":
			ts = 0
		case "drift":
			ts = pos * 104 / 100
		case "other":
			ts += 123 * S
		case "missing":
			if pos >= 8*S {
				ts += S
			}
		case "extra":
			if pos >= 8*S {
				ts -= S
			}
		case "intro":
			if pos < 3*S {
				ts = pos
			} else {
				ts += 110 * S
			}
		}
		seed := int(ts/200000) * 271
		for y := range 108 {
			for x := range 192 {
				u := (x + int(ts/5500) + seed + 50000) % 192
				v := (y + int(ts/8400) + seed*7 + 50000) % 108
				k := (u/24 + 8*(v/18) + seed) * 1234567
				buf[y*192+x] = byte(30 + ((k*k>>11)^k)&191)
			}
		}
		if f.kind == "black" && pos < 3*S {
			clear(buf)
		}
		if _, e = w.Write(buf); e != nil {
			break
		}
	}
	w.Close()
	if e = c.Wait(); e != nil {
		t.Fatal(e, errlog.String())
	}
	info, e := Tool{2}.Probe(context.Background(), path)
	if e != nil {
		t.Fatal(e)
	}
	return Source{path, info}
}
func runFixture(t *testing.T, dir string, a, b Source, want int64, class string, hints []int64, mode string) Result {
	t.Helper()
	ctx := context.Background()
	tool := Tool{2}
	start := time.Now()
	r, e := tool.Analyze(ctx, a, b, Limits{70, 12, 120}, hints)
	t.Logf("analysis=%v windows=%d sampled=%.2fs class=%s offset=%d residual=%d", time.Since(start), r.Windows, float64(r.Decoded)/1e6, r.Class, r.Offset, r.Residual)
	if e != nil {
		t.Fatalf("%v %+v", e, r)
	}
	if class == "reject" {
		if r.OK() {
			t.Fatalf("FALSE AUTOMATIC APPROVAL %+v", r)
		}
		return r
	}
	if class == "drift" {
		if r.Class != "drift" || r.Ratio < 1.035 || r.Ratio > 1.045 {
			t.Fatalf("expected drift %+v", r)
		}
		if tool.Mux(ctx, a, b, r, "", filepath.Join(dir, "forbidden.mkv")) == nil {
			t.Fatal("unapproved retime")
		}
	} else if !r.OK() || abs(r.Offset-want) > 20000 {
		t.Fatalf("want %d got %+v", want, r)
	}
	out := filepath.Join(dir, "result.mkv")
	start = time.Now()
	if e = tool.Mux(ctx, a, b, r, mode, out); e != nil {
		t.Fatal(e)
	}
	t.Log("mux", time.Since(start))
	start = time.Now()
	o, e := tool.Validate(ctx, a, b, r, out)
	if e != nil {
		t.Fatalf("%v lengths %d %d start %d %d input %d %d", e, o.Length, o.ALength, o.VStart, o.AStart, b.VStart, b.AStart)
	}
	t.Log("validate", time.Since(start))
	// Independently decode the pulse. Its first sample should land 8s after A's first picture.
	raw, e := exec.Command("ffmpeg", "-v", "error", "-i", out, "-map", "0:a:0", "-f", "s16le", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	var first int64 = -1
	for i := 0; i < len(raw)-1; i += 2 {
		if int16(binary.LittleEndian.Uint16(raw[i:])) > 1000 {
			first = int64(i/2) * S / 48000
			break
		}
	}
	event := first + o.AStart - o.VStart
	if class == "drift" {
		event -= 320000
	}
	t.Logf("independent pulse error %d us", event-8*S)
	if abs(event-8*S) > 20000 {
		t.Fatal("pulse", event)
	}
	hash := func(p string) string {
		data, e := exec.Command("ffmpeg", "-v", "error", "-i", p, "-map", "0:v:0", "-c", "copy", "-f", "hash", "pipe:1").Output()
		if e != nil {
			t.Fatal(e)
		}
		return string(data)
	}
	if hash(a.Path) != hash(out) {
		t.Fatal("changed video packets")
	}
	return r
}
func TestMedia(t *testing.T) {
	if testing.Short() {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	a := fixtureFile(t, dir, "a", fixture{})
	cases := []struct {
		name  string
		f     fixture
		class string
	}{
		{"zero", fixture{}, "ok"}, {"plus40", fixture{delay: 40000}, "ok"}, {"minus40", fixture{delay: -40000}, "ok"},
		{"plus125", fixture{delay: 125000, fps: 40}, "ok"}, {"minus250", fixture{delay: -250000, fps: 40}, "ok"},
		{"plus500", fixture{delay: 500000}, "ok"}, {"minus1200", fixture{delay: -1200000}, "ok"},
		{"plus2420", fixture{delay: 2420000, fps: 50}, "ok"}, {"large", fixture{delay: 5200000}, "ok"},
		{"nonzero", fixture{origin: 3 * S, audio: 120000}, "ok"}, {"early", fixture{origin: 2 * S, audio: -120000}, "ok"},
		{"letterbox", fixture{filter: "scale=128:72,pad=128:88:0:8"}, "ok"},
		{"black", fixture{kind: "black"}, "ok"}, {"vfr", fixture{filter: "select='not(eq(mod(n,7),2))'"}, "ok"},
		{"duration", fixture{filter: "trim=duration=15"}, "ok"},
		{"static", fixture{kind: "static"}, "reject"}, {"unrelated", fixture{kind: "other"}, "reject"},
		{"intro", fixture{kind: "intro"}, "reject"}, {"missing", fixture{kind: "missing"}, "reject"},
		{"extra", fixture{kind: "extra"}, "reject"}, {"drift", fixture{kind: "drift"}, "drift"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			b := fixtureFile(t, d, "b", c.f)
			runFixture(t, d, a, b, c.f.delay, c.class, nil, "pitch")
			if c.class == "drift" {
				runFixture(t, t.TempDir(), a, b, 0, "drift", nil, "tempo")
			}
			if c.name == "static" {
				runFixture(t, t.TempDir(), a, b, 0, "reject", []int64{2420000}, "")
			}
			if c.name == "zero" {
				runFixture(t, t.TempDir(), a, b, 0, "ok", []int64{-2100000}, "")
			}
		})
	}
}
func TestDecision(t *testing.T) {
	for _, offset := range []int64{-250000, 125000, 0} {
		r := Result{Offset: offset}
		if r.AudioStart(Source{Info: Info{AStart: 90000, VStart: 50000}}) != offset+40000 {
			t.Error(offset)
		}
	}
}
