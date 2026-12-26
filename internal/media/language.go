package media

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math/bits"
	"os"
)

// Some Matroska muxers canonicalize ISO 639-2/T "deu" to 639-2/B "ger".
// Only inspect the bounded header of our new staging file, never media payload.
// The language element is fixed-width, so no cue or cluster offsets change.
func germanTrack(f *os.File) error {
	header, e := io.ReadAll(io.LimitReader(f, 65536))
	if e != nil {
		return e
	}
	id, _, next, ok := element(header, 0)
	if !ok || id != 0x1a45dfa3 {
		return fmt.Errorf("EBML-Kopf fehlt")
	}
	id, start, _, ok := element(header, next)
	if !ok || id != 0x18538067 {
		return fmt.Errorf("Matroska-Segment fehlt")
	}
	for start < len(header) {
		id, data, end, ok := element(header, start)
		if !ok || end > len(header) || id == 0x1f43b675 {
			break
		}
		if id == 0x1654ae6b {
			tracks := header[data:end]
			changed, e := normalizeLanguage(tracks)
			if e != nil {
				return e
			}
			if changed {
				_, e = f.WriteAt(tracks, int64(data))
			}
			return e
		}
		start = end
	}
	return fmt.Errorf("Spurinformationen im Kopf nicht eindeutig")
}

// Read one EBML element descriptor, preserving the ID's marker bit.
func element(p []byte, off int) (id, start, end int, ok bool) {
	if off >= len(p) {
		return
	}
	n := bits.LeadingZeros8(p[off]) + 1
	if n > 4 || off+n >= len(p) {
		return
	}
	for _, v := range p[off : off+n] {
		id = id<<8 | int(v)
	}
	off += n
	n = bits.LeadingZeros8(p[off]) + 1
	if n > 8 || off+n > len(p) {
		return
	}
	size := int(p[off] & (0xff >> n))
	for _, v := range p[off+1 : off+n] {
		size = size<<8 | int(v)
	}
	return id, off + n, off + n + size, true
}
func normalizeLanguage(tracks []byte) (bool, error) {
	bad := fmt.Errorf("Fehler in Matroska-Spurdaten")
	var crc, lang []byte
	for i := 0; i < len(tracks); {
		id, start, end, ok := element(tracks, i)
		if !ok || end > len(tracks) {
			return false, bad
		}
		if id == 0xbf {
			if i != 0 || start != 2 || end != 6 {
				return false, bad
			}
			crc = tracks[start:end]
			if binary.LittleEndian.Uint32(crc) != crc32.ChecksumIEEE(tracks[end:]) {
				return false, bad
			}
		}
		if id == 0xae {
			audio := false
			var tag []byte
			for k := start; k < end; {
				key, a, b, ok := element(tracks, k)
				if !ok || b > end {
					return false, bad
				}
				if key == 0x83 {
					audio = b-a == 1 && tracks[a] == 2
				}
				if key == 0x22b59c {
					tag = tracks[a:b]
				}
				k = b
			}
			if audio {
				if lang != nil || len(tag) != 3 {
					return false, bad
				}
				lang = tag
			}
		}
		i = end
	}
	switch string(lang) {
	case "deu":
		return false, nil
	case "ger":
		copy(lang, "deu")
		if crc != nil {
			binary.LittleEndian.PutUint32(crc, crc32.ChecksumIEEE(tracks[6:]))
		}
		return true, nil
	default:
		return false, fmt.Errorf("Unerwartete Audiosprache %q", lang)
	}
}
