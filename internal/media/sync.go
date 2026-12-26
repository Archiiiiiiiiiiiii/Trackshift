package media

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
)

type Limits struct{ Windows, Range, Seconds int }
type Point struct {
	A, B, Offset, Spread, FrameUS int64
	Score, Margin                 float64
	Pairs                         int
}
type Result struct {
	Class, Reason                               string
	Offset, Residual, Drift, Precision, Decoded int64
	Ratio                                       float64
	Points                                      []Point
	Windows                                     int
	Tried                                       []int64
}

func (r Result) OK() bool { return r.Class == "aligned" || r.Class == "offset" }
func median(v []int64) int64 {
	s := slices.Clone(v)
	slices.Sort(s)
	return (s[len(s)/2] + s[(len(s)-1)/2]) / 2
}
func period(fs []Frame) int64 {
	var d []int64
	for i := 1; i < len(fs); i++ {
		if x := fs[i].T - fs[i-1].T; x > 0 {
			d = append(d, x)
		}
	}
	if len(d) == 0 {
		return S
	}
	return median(d)
}

// Each vote uses a different frame. A distant alternative of equal quality
// is evidence against uniqueness. Motionless sequences cannot authorize a job.
func match(a, b []Frame, coarse bool) (Point, bool) {
	if len(a) < 6 || len(b) < 6 {
		return Point{}, false
	}
	var votes, samples []int64
	var score, margin float64
	var moving int
	step := max(1, len(a)/24)
	for i := 0; i < len(a); i += step {
		x := a[i]
		if !x.Valid {
			continue
		}
		best, j := -1., 0
		sim := make([]float64, len(b))
		for k, y := range b {
			s := Similarity(x, y)
			sim[k] = s
			if s > best {
				best = s
				j = k
			}
		}
		if best < .78 {
			continue
		}
		second := -1.
		for k, s := range sim {
			if abs(b[k].T-b[j].T) > 300000 {
				second = max(second, s)
			}
		}
		if second < 0 || best-second < .002 {
			continue
		}
		votes = append(votes, x.T-b[j].T)
		samples = append(samples, x.T)
		score += best
		margin += best - second
		if i > 0 && a[i-step].Valid && Similarity(x, a[i-step]) < .9995 {
			moving++
		}
	}
	n := len(votes)
	if n < 5 || moving < 3 || n*step*3 < len(a) || samples[n-1]-samples[0] < 400000 {
		return Point{}, false
	}
	mid := median(votes)
	var dev []int64
	inliers := 0
	frame := max(period(a), period(b))
	for _, d := range votes {
		v := abs(d - mid)
		dev = append(dev, v)
		if v <= max(frame, 50000) {
			inliers++
		}
	}
	p := Point{median(samples), median(samples) - mid, mid, median(dev), frame, score / float64(n), margin / float64(n), n}
	if coarse {
		return p, inliers*2 >= n && p.Score >= .81
	}
	return p, inliers*4 >= n*3 && p.Spread <= max(22000, frame/2+1500) && p.Score >= .87 && p.Margin >= .009
}

func classify(r *Result, length int64) {
	ps := r.Points
	r.Class = "uncertain"
	r.Reason = "Zu wenige eindeutige, bewegte Bildfolgen über die gesamte Laufzeit"
	if len(ps) == 0 {
		r.Class = "incompatible"
		r.Reason = "Keine eindeutige visuelle Übereinstimmung. Schnitt oder Quellen prüfen"
		return
	}
	slices.SortFunc(ps, func(a, b Point) int { return int(a.A - b.A) })
	var v []int64
	for _, p := range ps {
		v = append(v, p.Offset)
		r.Precision = max(r.Precision, p.FrameUS/2+1000, p.Spread)
	}
	r.Offset = median(v)
	r.Residual = 0
	for _, x := range v {
		r.Residual = max(r.Residual, abs(x-r.Offset))
	}
	begin := max(0, r.Offset)
	common := length - abs(r.Offset)
	if len(ps) < 3 || common < length*60/100 || ps[0].A > begin+common*32/100 || ps[len(ps)-1].A < begin+common*68/100 {
		return
	}
	middle := false
	for _, p := range ps {
		if p.A >= begin+common*33/100 && p.A <= begin+common*67/100 {
			middle = true
		}
	}
	if !middle {
		return
	}
	if r.Residual <= 20000 && abs(v[0]-v[len(v)-1]) <= 30000 && r.Precision <= 36000 {
		r.Class = "offset"
		if abs(r.Offset) <= 1000 {
			r.Class = "aligned"
		}
		r.Reason = "Eindeutige Bildfolgen am Anfang, in der Mitte und am Ende. Alle Abweichungen ≤ 20 ms"
		return
	}
	if r.Residual <= 20000 {
		r.Reason = "Zeitauflösung oder Verlauf für eine Freigabe unzureichend"
		return
	}
	r.Class = "cuts"
	r.Reason = "Widersprüchliche Versätze. Unterschiedliche Schnittfassungen möglich"
	// Fit A = ratio*B + intercept using every independent region.
	var x, y, xx, xy float64
	for _, p := range ps {
		a, b := float64(p.A), float64(p.B)
		x += b
		y += a
		xx += b * b
		xy += a * b
	}
	n := float64(len(ps))
	if n < 5 || n*xx <= x*x {
		return
	}
	ratio := (n*xy - x*y) / (n*xx - x*x)
	intercept := (y - ratio*x) / n
	var worst float64
	for _, p := range ps {
		worst = max(worst, math.Abs(float64(p.A)-ratio*float64(p.B)-intercept))
	}
	if worst <= 20000 && math.Abs(ratio-1)*float64(length) > 50000 {
		r.Class = "drift"
		r.Ratio = ratio
		r.Offset = int64(math.Round(intercept))
		r.Drift = int64(math.Round((ratio - 1) * float64(length) / ratio))
		r.Residual = int64(math.Ceil(worst))
		r.Reason = "Fortlaufende Zeitabweichung. Korrektur erfordert neue Tonkodierung und ausdrückliche Freigabe"
	}
}

type analysis struct {
	ctx  context.Context
	tool Tool
	lim  Limits
	r    Result
}

func (m *analysis) window(s Source, from, dur, step int64) ([]Frame, error) {
	if from < 0 {
		dur += from
		from = 0
	}
	dur = min(dur, s.Length-from)
	if dur < 100000 {
		return nil, nil
	}
	if m.r.Windows >= m.lim.Windows {
		return nil, fmt.Errorf("Analysefenster ausgeschöpft")
	}
	m.r.Windows++
	m.r.Decoded += dur
	return m.tool.Frames(m.ctx, s, from, dur, step)
}
func (m *analysis) region(a, b Source, pos int64, candidates []int64) (Point, bool, error) {
	const span int64 = 1350000
	start := pos - span/2
	ref, e := m.window(a, start, span, 0)
	if e != nil || len(ref) < 6 {
		return Point{}, false, e
	}
	verify := func(guess int64) (Point, bool, error) {
		other, e := m.window(b, start-guess-380000, span+760000, 0)
		if e != nil {
			return Point{}, false, e
		}
		p, ok := match(ref, other, false)
		return p, ok && abs(p.Offset) <= int64(m.lim.Range)*S, nil
	}
	// A failed prediction may not suppress independent fallback measurements.
	for _, guess := range candidates {
		if abs(guess) > int64(m.lim.Range)*S {
			continue
		}
		if !slices.Contains(m.r.Tried, guess) {
			m.r.Tried = append(m.r.Tried, guess)
		}
		if p, ok, e := verify(guess); ok || e != nil {
			return p, ok, e
		}
	}
	for radius := min(4, m.lim.Range); ; radius = min(radius*4, m.lim.Range) {
		rad := int64(radius) * S
		scan, e := m.window(b, start-rad, span+2*rad, 90000)
		if e != nil {
			return Point{}, false, e
		}
		if p, ok := match(ref, scan, true); ok {
			if p, ok, e := verify(p.Offset); ok || e != nil {
				return p, ok, e
			}
		}
		if radius >= m.lim.Range || (start <= rad && start+span+rad >= b.Length) {
			break
		}
	}
	return Point{}, false, nil
}
func (t Tool) Analyze(ctx context.Context, a, b Source, lim Limits, hints []int64) (Result, error) {
	m := analysis{ctx: ctx, tool: t, lim: lim}
	length := min(a.Length, b.Length)
	if length < 6*S {
		return Result{Class: "uncertain", Reason: "Video zu kurz für drei unabhängige Messungen"}, nil
	}
	delta := a.Length - b.Length
	base := append(slices.Clone(hints), 0, delta, a.VStart-b.VStart)
	for _, pct := range []int64{15, 50, 85, 29, 71, 7, 93, 40, 60} {
		if e := ctx.Err(); e != nil {
			return m.r, e
		}
		pos := length * pct / 100
		if pos < 700000 || pos > length-700000 {
			continue
		}
		candidates := slices.Clone(base)
		if len(m.r.Points) > 0 {
			last := m.r.Points[len(m.r.Points)-1]
			candidates = append([]int64{last.Offset}, candidates...)
		}
		candidates = append(candidates, delta*pct/100)
		var unique []int64
		for _, c := range candidates {
			if !slices.ContainsFunc(unique, func(x int64) bool { return abs(x-c) < 200000 }) {
				unique = append(unique, c)
			}
		}
		p, ok, e := m.region(a, b, pos, unique)
		if e != nil {
			return m.r, e
		}
		if ok {
			if !slices.ContainsFunc(m.r.Points, func(q Point) bool { return abs(q.A-p.A) < 1250000 || abs(q.B-p.B) < 1250000 }) {
				m.r.Points = append(m.r.Points, p)
			}
		}
		if len(m.r.Points) >= 3 {
			classify(&m.r, length)
			if m.r.OK() && len(m.r.Points) >= 3 {
				// Explain the end difference. Large unmatched tails may hide a different edit.
				if abs(delta) > max(3*S, abs(m.r.Offset)+S) {
					m.r.Class = "uncertain"
					m.r.Reason = "Ungeklärte Abweichung der Endzeiten"
				}
				return m.r, nil
			}
			if len(m.r.Points) >= 6 {
				break
			}
		}
	}
	classify(&m.r, length)
	return m.r, nil
}

// Nearby returns the strongest nearby B frame for an operator-selected A frame.
func (t Tool) Nearby(ctx context.Context, a, b Source, ta, tb int64) (int64, error) {
	x, e := t.Frames(ctx, a, max(0, ta-100000), 300000, 0)
	if e != nil {
		return 0, e
	}
	y, e := t.Frames(ctx, b, max(0, tb-2500000), 5*S, 0)
	if e != nil {
		return 0, e
	}
	if len(x) == 0 || len(y) == 0 {
		return 0, fmt.Errorf("Keine Bilder")
	}
	ref := x[Nearest(x, ta)]
	sort.SliceStable(y, func(i, j int) bool { return Similarity(ref, y[i]) > Similarity(ref, y[j]) })
	if Similarity(ref, y[0]) < .75 {
		return 0, fmt.Errorf("Kein ähnliches Bild gefunden")
	}
	return y[0].T, nil
}
