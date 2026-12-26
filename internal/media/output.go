package media

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

func (r Result) AudioStart(b Source) int64 {
	delta := b.AStart - b.VStart
	if r.Class == "drift" {
		delta = int64(math.Round(float64(delta) * r.Ratio))
	}
	return delta + r.Offset
}
func (t Tool) Mux(ctx context.Context, a, b Source, r Result, mode, out string) error {
	return t.MuxTracked(ctx, a, b, r, mode, out, nil)
}
func (t Tool) MuxTracked(ctx context.Context, a, b Source, r Result, mode, out string, track func(*os.File) error) error {
	if !r.OK() && (r.Class != "drift" || r.Ratio < .92 || r.Ratio > 1.08 || (mode != "tempo" && mode != "pitch") || r.Residual > 20000) {
		return fmt.Errorf("Keine bestätigte, unterstützte Zeitkorrektur")
	}
	// Shift BOTH streams if necessary, never trim the beginning of B.
	rel := r.AudioStart(b)
	lead := max(0, -rel)
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-n", "-copyts"}
	for i, s := range []Source{a, b} {
		shift := lead - a.VStart
		if i == 1 {
			shift = lead + rel - b.AStart
		}
		args = append(args, input()...)
		args = append(args, "-itsoffset", Seconds(shift), "-i", s.Path)
	}
	args = append(args, "-map", fmt.Sprintf("0:%d", a.Video.Index), "-map", fmt.Sprintf("1:%d", b.Audio.Index), "-map_metadata", "-1", "-map_metadata:s", "-1", "-map_chapters", "-1", "-c:v", "copy")
	if r.Class == "drift" {
		rate, e := strconv.Atoi(b.Audio.SampleRate)
		if e != nil || rate < 8000 || b.Audio.Channels > 8 {
			return fmt.Errorf("Abtastrate oder Kanäle nicht unterstützt")
		}
		filter := fmt.Sprintf("rubberband=tempo=%.10f:window=short:channels=together", 1/r.Ratio)
		if mode == "pitch" {
			filter = fmt.Sprintf("asetrate=%d,aresample=%d:filter_size=64", int(math.Round(float64(rate)/r.Ratio)), rate)
		}
		// Filters may rescale an absolute start PTS. Anchor the first sample explicitly.
		args = append(args, "-af", filter+",asetpts=PTS-STARTPTS+"+Seconds(lead+rel)+"/TB", "-c:a", "flac", "-threads", t.threads())
	} else {
		args = append(args, "-c:a", "copy")
	}
	args = append(args, "-metadata:s:a:0", "language=deu", "-disposition:a:0", "default", "-avoid_negative_ts", "disabled", "-f", "matroska", out)
	return writeContainer(ctx, args, out, track)
}
func (s Stream) rotation() int {
	for _, d := range s.Side {
		if d.Rotation != 0 {
			return d.Rotation
		}
	}
	return 0
}
func preserved(x, y Stream) bool {
	if x.Codec != y.Codec || x.Width != y.Width || x.Height != y.Height || x.Pixel != y.Pixel || x.rotation() != y.rotation() {
		return false
	}
	for _, p := range [][2]string{{x.SAR, y.SAR}, {x.DAR, y.DAR}, {x.Transfer, y.Transfer}, {x.Primaries, y.Primaries}, {x.Space, y.Space}, {x.Range, y.Range}} {
		if p[0] != "" && p[0] != "N/A" && p[0] != "unknown" && p[0] != p[1] {
			return false
		}
	}
	return true
}
func (t Tool) Validate(ctx context.Context, a, b Source, r Result, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	st, e := os.Stat(path)
	if e != nil {
		return Info{}, e
	}
	if st.Size() == 0 || (!r.OK() && r.Class != "drift") || len(r.Points) < 3 || r.Residual > 20000 {
		return Info{}, fmt.Errorf("Leere Datei oder unzureichende Messungen")
	}
	o, e := t.probe(ctx, path, abs(r.AudioStart(b)))
	if e != nil {
		return o, e
	}
	if o.Check(true) != nil || o.Streams != 2 || o.Chapters != 0 || !strings.Contains(o.Format, "matroska") || o.Audio.Tags["language"] != "deu" || o.Audio.Disposition.Default != 1 {
		return o, fmt.Errorf("Containerprüfung fehlgeschlagen (%s, %d Spuren, %d Kapitel, Sprache %q, Standard %d, Prüfung %v)", o.Format, o.Streams, o.Chapters, o.Audio.Tags["language"], o.Audio.Disposition.Default, o.Check(true))
	}
	codec := b.Audio.Codec
	alen := b.ALength
	if r.Class == "drift" {
		codec = "flac"
		alen = int64(float64(alen) * r.Ratio)
	}
	if !preserved(a.Video, o.Video) || o.Audio.Codec != codec || o.Audio.Channels != b.Audio.Channels || o.Audio.SampleRate != b.Audio.SampleRate || (b.Audio.Layout != "" && b.Audio.Layout != o.Audio.Layout) {
		return o, fmt.Errorf("Stream-Eigenschaften verändert. Video, Farbe, Rotation oder Ton prüfen")
	}
	if d := o.AStart - o.VStart - r.AudioStart(b); abs(d) > 2000 {
		return o, fmt.Errorf("Tonanfang weicht um %d µs ab", d)
	}
	if abs(o.Length-a.Length) > 100000 || abs(o.ALength-alen) > 120000 {
		return o, fmt.Errorf("Unplausible Laufzeiten (µs) Video %d/%d, Ton %d/%d", o.Length, a.Length, o.ALength, alen)
	}
	// Require actual decoded video and audio at representative positions, including near EOF.
	for _, pct := range []int64{0, 50, 98} {
		pos := max(0, min(o.Length+o.VStart-o.Start, o.ALength+o.AStart-o.Start)*pct/100)
		if pct == 98 {
			pos = max(0, min(o.Length+o.VStart, o.ALength+o.AStart)-o.Start-350000)
		}
		args := []string{"-v", "error", "-xerror", "-nostdin", "-threads", t.threads()}
		if pos > 0 {
			args = append(args, "-ss", Seconds(pos))
		}
		args = append(args, input()...)
		args = append(args, "-i", path, "-map", "0:v:0", "-map", "0:a:0", "-t", "0.25", "-vf", "scale=64:36", "-threads", "1", "-f", "framecrc", "pipe:1")
		lines, _, err := run(ctx, "ffmpeg", args, 1<<20)
		if err != nil {
			return o, err
		}
		for i, start := range []int64{o.VStart, o.AStart} {
			if start-o.Start <= pos+100000 && !strings.Contains(string(lines), fmt.Sprintf("\n%d,", i)) {
				return o, fmt.Errorf("Spur %d bei %s s nicht lesbar", i, Seconds(pos))
			}
		}
	}
	// Where the streams end at different times also decode the longer tail.
	videoEnd, audioEnd := o.VStart+o.Length, o.AStart+o.ALength
	if abs(videoEnd-audioEnd) > 300000 {
		stream := "0:v:0"
		if audioEnd > videoEnd {
			stream = "0:a:0"
		}
		pos := max(0, max(videoEnd, audioEnd)-o.Start-250000)
		args := []string{"-v", "error", "-xerror", "-nostdin", "-threads", t.threads(), "-ss", Seconds(pos)}
		args = append(args, input()...)
		args = append(args, "-i", path, "-map", stream, "-t", "0.25", "-threads", "1", "-f", "framecrc", "pipe:1")
		lines, _, err := run(ctx, "ffmpeg", args, 1<<20)
		if err != nil {
			return o, err
		}
		if !strings.Contains(string(lines), "\n0,") {
			return o, fmt.Errorf("Ende der längeren Spur nicht lesbar")
		}
	}
	return o, nil
}
