package discovery

import (
	"path/filepath"
	"testing"
)

func TestEpisode(t *testing.T) {
	for s, want := range map[string]string{
		"S01E01.mkv": "S01E01", "x.s1e1.mp4": "S01E01", "1x01.mkv": "S01E01", "01x01.mkv": "S01E01", "Season 01/Episode 01.mkv": "S01E01", "Staffel 01/Folge 01.avi": "S01E01", "Specials/03.mkv": "S00E03", "S01E01E02.mkv": "", "S01E01-S01E02.mkv": "", "S01E01-02.mkv": "", "Season 02/S01E01.mkv": "", "title.mkv": "", "S01E01.S02E02.mkv": "",
	} {
		if got := Episode(filepath.FromSlash(s)); got != want {
			t.Errorf("%s %q want %q", s, got, want)
		}
	}
}
func TestMatch(t *testing.T) {
	for _, p := range Match([]string{"S1E1.mkv", "S1E1.mp4", "S2E2.mp4"}, []string{"1x01.mkv", "3x01.mkv"}, false) {
		if p.Reason == "" {
			t.Fatal(p)
		}
	}
	if Match([]string{"A.mkv"}, []string{"B.mkv"}, true)[0].Reason != "" {
		t.Fatal("movie")
	}
	if Match([]string{"A.mkv", "B.mkv"}, []string{"B.mkv"}, true)[0].Reason == "" {
		t.Fatal("movie ambiguity")
	}
}
