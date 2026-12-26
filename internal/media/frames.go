package media

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"regexp"
	"slices"
	"strconv"
)

const W, H = 64, 36

type Frame struct {
	T     int64
	Vec   []float32
	Valid bool
}

var pts = regexp.MustCompile("n:\\s*[0-9]+\\s+pts:\\s*(-?[0-9]+)\\s+pts_time:")

func (t Tool) raw(ctx context.Context, s Source, start, dur int64, step int64, preview bool) ([]int64, []byte, error) {
	w, h, bpp, limit, fmtName := W, H, 1, 1200, "gray"
	if preview {
		w, h, bpp, limit, fmtName = 480, 270, 3, 80, "rgb24"
	}
	// Keep input PTS through the filter graph. showinfo and rawvideo see exactly the same frames.
	f := "trim=end=" + Seconds(s.VStart+start+dur) + ","
	if step > 0 {
		f += "select='isnan(prev_selected_t)+gte(t-prev_selected_t," + Seconds(step) + ")',"
	}
	f += fmt.Sprintf("scale=%d:%d:flags=area,format=%s,settb=AVTB,showinfo=checksum=0", w, h, fmtName)
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info", "-copyts", "-filter_threads", "1", "-threads", t.threads(), "-ss", s.seek(start)}
	args = append(args, input()...)
	args = append(args, "-i", s.Path, "-map", fmt.Sprintf("0:%d", s.Video.Index), "-vf", f, "-fps_mode", "passthrough", "-frames:v", strconv.Itoa(limit), "-threads", "1", "-f", "rawvideo", "pipe:1")
	raw, log, e := run(ctx, "ffmpeg", args, w*h*bpp*limit)
	if e != nil {
		return nil, nil, e
	}
	n := len(raw) / (w * h * bpp)
	matches := pts.FindAllStringSubmatch(log, -1)
	if n == 0 {
		return nil, nil, nil
	}
	if len(matches) < n || len(raw) != n*w*h*bpp {
		return nil, nil, fmt.Errorf("Fehlende Bildzeitstempel (%d/%d)", len(matches), n)
	}
	ts := make([]int64, n)
	for i, m := range matches[:n] {
		v, e := strconv.ParseInt(m[1], 10, 64)
		if e != nil {
			return nil, nil, e
		}
		ts[i] = v - s.VStart
	}
	return ts, raw, nil
}
func (t Tool) Frames(ctx context.Context, s Source, start, dur, step int64) ([]Frame, error) {
	ts, raw, e := t.raw(ctx, s, start, dur, step, false)
	if e != nil {
		return nil, e
	}
	frames := make([]Frame, len(ts))
	for i, v := range ts {
		frames[i] = fingerprint(v, raw[i*W*H:(i+1)*W*H])
	}
	return frames, nil
}
func fingerprint(t int64, p []byte) Frame {
	// Remove symmetric dark borders before sampling the central field.
	dark := func(x, y, dx, dy, n int) bool {
		lit := 0
		for range n {
			if p[y*W+x] > 22 {
				lit++
			}
			x += dx
			y += dy
		}
		return lit <= n/32
	}
	bx, by := 0, 0
	for by < H/5 && dark(0, by, 1, 0, W) && dark(0, H-1-by, 1, 0, W) {
		by++
	}
	for bx < W/5 && dark(bx, 0, 0, 1, H) && dark(W-1-bx, 0, 0, 1, H) {
		bx++
	}
	const cols, rows = 30, 17
	v := make([]float32, cols*rows)
	var mean, norm float64
	for j := range rows {
		for i := range cols {
			x := bx + 1 + (W-2*bx-3)*i/cols
			y := by + 1 + (H-2*by-3)*j/rows
			k := y*W + x
			a := float32(int(p[k])+int(p[k+1])+int(p[k+W])+int(p[k+W+1])) * .25
			v[j*cols+i] = a
			mean += float64(a)
		}
	}
	mean /= float64(len(v))
	for i, a := range v {
		v[i] = a - float32(mean)
		norm += float64(v[i] * v[i])
	}
	if norm < 36*float64(len(v)) {
		return Frame{T: t}
	}
	scale := float32(1 / math.Sqrt(norm))
	for i := range v {
		v[i] *= scale
	}
	return Frame{t, v, true}
}
func Similarity(a, b Frame) float64 {
	if !a.Valid || !b.Valid {
		return -1
	}
	var dot float32
	for i, x := range a.Vec {
		dot += x * b.Vec[i]
	}
	return min(1, float64(dot))
}
func Nearest(fs []Frame, t int64) int {
	i, _ := slices.BinarySearchFunc(fs, t, func(f Frame, t int64) int { return int(f.T - t) })
	if i > 0 && (i == len(fs) || t-fs[i-1].T <= fs[i].T-t) {
		i--
	}
	return i
}

// Preview is bounded and generated on demand. Direction selects a strict PTS neighbor.
func (t Tool) Preview(ctx context.Context, s Source, pos int64, dir int) (int64, []byte, error) {
	start := max(0, pos-400000)
	ts, p, e := t.raw(ctx, s, start, 900000, 0, true)
	if e != nil {
		return 0, nil, e
	}
	best := -1
	for i, v := range ts {
		if (dir < 0 && v >= pos) || (dir > 0 && v <= pos) {
			continue
		}
		if best < 0 || abs(v-pos) < abs(ts[best]-pos) {
			best = i
		}
	}
	if best < 0 {
		return 0, nil, fmt.Errorf("Kein Bild in der Nähe")
	}
	img := image.NewRGBA(image.Rect(0, 0, 480, 270))
	p = p[best*480*270*3:]
	for i := range 480 * 270 {
		copy(img.Pix[i*4:], p[i*3:i*3+3])
		img.Pix[i*4+3] = 255
	}
	var buf bytes.Buffer
	e = jpeg.Encode(&buf, img, nil)
	return ts[best], buf.Bytes(), e
}
func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
