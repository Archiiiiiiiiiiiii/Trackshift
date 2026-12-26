package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// All internal timestamps are integer microseconds.
const S int64 = 1000000

func Seconds(t int64) string { return strconv.FormatFloat(float64(t)/1e6, 'f', 6, 64) }
func micros(s string) int64  { v, _ := strconv.ParseFloat(s, 64); return int64(math.Round(v * 1e6)) }
func Rate(s string) float64 {
	p := strings.Split(s, "/")
	if len(p) != 2 {
		return 0
	}
	a, _ := strconv.ParseFloat(p[0], 64)
	b, _ := strconv.ParseFloat(p[1], 64)
	if b <= 0 {
		return 0
	}
	return a / b
}

type Tool struct{ Threads int }

func (t Tool) threads() string { return strconv.Itoa(max(1, t.Threads)) }

type Stream struct {
	Index                   int
	Type                    string `json:"codec_type"`
	Codec                   string `json:"codec_name"`
	Width, Height, Channels int
	Start                   string `json:"start_time"`
	Duration                string
	Avg                     string `json:"avg_frame_rate"`
	FPS                     string `json:"r_frame_rate"`
	SampleRate              string `json:"sample_rate"`
	Layout                  string `json:"channel_layout"`
	Pixel                   string `json:"pix_fmt"`
	SAR                     string `json:"sample_aspect_ratio"`
	DAR                     string `json:"display_aspect_ratio"`
	Space                   string `json:"color_space"`
	Transfer                string `json:"color_transfer"`
	Primaries               string `json:"color_primaries"`
	Range                   string `json:"color_range"`
	Tags                    map[string]string
	Side                    []struct{ Rotation int } `json:"side_data_list"`
	Disposition             struct {
		Default int
		Cover   int `json:"attached_pic"`
	}
}
type Info struct {
	Raw                                    json.RawMessage
	Video, Audio                           Stream
	Videos, Audios, Streams, Chapters      int
	Format                                 string
	Start, VStart, AStart, Length, ALength int64
	VFR                                    bool
}

func (d Info) Check(audio bool) error {
	if d.Videos != 1 || d.Video.Width <= 0 || d.Length < 1 {
		return fmt.Errorf("Erwartet ein eindeutiges Video mit Laufzeit, gefunden %d", d.Videos)
	}
	if audio && d.Audios != 1 {
		return fmt.Errorf("%d Tonspuren gefunden. Quelle B mit genau einer Tonspur wählen", d.Audios)
	}
	if d.Video.Start == "" || audio && (d.Audio.Start == "" || d.ALength <= 0) {
		return fmt.Errorf("Startzeit oder Laufzeit nicht sicher bestimmbar")
	}
	return nil
}
func (s Stream) length(start int64) int64 {
	if d := micros(s.Duration); d > 0 {
		return d
	}
	for k, v := range s.Tags {
		if strings.EqualFold(k, "duration") {
			var h, m int
			var sec float64
			if _, e := fmt.Sscanf(v, "%d:%d:%f", &h, &m, &sec); e == nil {
				return int64(h*3600+m*60)*S + int64(sec*1e6) - start
			}
		}
	}
	return 0
}

type limitBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, fmt.Errorf("Prozessausgabe überschreitet Limit")
	}
	return b.Buffer.Write(p)
}
func run(ctx context.Context, bin string, args []string, limit int) ([]byte, string, error) {
	return runWithFile(ctx, bin, args, limit, nil)
}
func runWithFile(ctx context.Context, bin string, args []string, limit int, dest *os.File) ([]byte, string, error) {
	c := exec.CommandContext(ctx, bin, args...)
	if dest != nil {
		c.ExtraFiles = []*os.File{dest}
	}
	first := len(c.ExtraFiles)
	defer func() {
		for _, f := range c.ExtraFiles[first:] {
			f.Close()
		}
	}()
	if err := pinInputs(c, bin); err != nil {
		return nil, "", err
	}
	out, log := &limitBuffer{limit: limit}, &limitBuffer{limit: 4 << 20}
	c.Stdout = out
	c.Stderr = log
	c.WaitDelay = 3 * time.Second
	err := c.Run()
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(log.String())
		if len(msg) > 900 {
			msg = msg[len(msg)-900:]
		}
		return nil, "", fmt.Errorf("%s %w %s", bin, err, msg)
	}
	return out.Bytes(), log.String(), nil
}

const formats = "mov,matroska,webm,avi,mpegts,mpeg,asf,flv,ogg,m4v,mov,mp4,m4a,3gp,3g2,mj2"

func input() []string { return []string{"-protocol_whitelist", "file", "-format_whitelist", formats} }
func (t Tool) Probe(ctx context.Context, path string) (Info, error) {
	return t.probe(ctx, path, 0)
}
func (t Tool) probe(ctx context.Context, path string, skew int64) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	args := input()
	if skew > 3*S {
		args = append(args, "-analyzeduration", strconv.FormatInt(skew+3*S, 10), "-probesize", "134217728")
	}
	args = append(args, "-v", "error", "-of", "json", "-show_format", "-show_streams", "-show_chapters", path)
	buf, _, e := run(ctx, "ffprobe", args, 4<<20)
	if e != nil {
		return Info{}, e
	}
	var p struct {
		Streams  []Stream
		Chapters []json.RawMessage
		Format   struct {
			Name     string `json:"format_name"`
			Start    string `json:"start_time"`
			Duration string
		}
	}
	if e = json.Unmarshal(buf, &p); e != nil {
		return Info{}, e
	}
	d := Info{Raw: buf, Format: p.Format.Name, Start: micros(p.Format.Start), Streams: len(p.Streams), Chapters: len(p.Chapters)}
	for _, s := range p.Streams {
		switch s.Type {
		case "video":
			if s.Disposition.Cover == 0 {
				d.Video = s
				d.Videos++
			}
		case "audio":
			d.Audio = s
			d.Audios++
		}
	}
	d.VStart = micros(d.Video.Start)
	d.AStart = micros(d.Audio.Start)
	if d.Video.Start == "" {
		d.VStart = d.Start
	}
	if d.Audio.Start == "" {
		d.AStart = d.Start
	}
	d.Length = d.Video.length(d.VStart)
	d.ALength = d.Audio.length(d.AStart)
	if d.Length <= 0 {
		d.Length = micros(p.Format.Duration) + d.Start - d.VStart
	}
	if d.ALength <= 0 {
		d.ALength = micros(p.Format.Duration) + d.Start - d.AStart
	}
	d.VFR = math.Abs(Rate(d.Video.Avg)-Rate(d.Video.FPS)) > 0.01
	return d, nil
}

type Source struct {
	Path string
	Info
}

func (s Source) seek(pos int64) string { return Seconds(max(0, pos+s.VStart-s.Start)) }
