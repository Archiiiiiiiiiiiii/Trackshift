package discovery

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"trackshift/internal/storage"
)

var full = regexp.MustCompile("(?i)(?:^|[^a-z0-9])(?:s([0-9]{1,3})[ ._-]*e([0-9]{1,4})|([0-9]{1,3})x([0-9]{1,4}))(?:$|[^0-9])")
var season = regexp.MustCompile("(?i)^(?:season|staffel|s)[ ._-]*([0-9]{1,3})$")
var episode = regexp.MustCompile("(?i)(?:^|[^a-z0-9])(?:episode|folge|ep?|teil)[ ._-]*([0-9]{1,4})(?:$|[^0-9])")
var multi = regexp.MustCompile("(?i)(?:e|x|episode |folge )[0-9]+(?:[ ._-]*[ex][0-9]+|[ ]*[-+&][ ]*(?:e|s)?[0-9]+)")
var simple = regexp.MustCompile("^([0-9]{1,3})(?:$|[ ._-])")

func Episode(p string) string {
	name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	if multi.MatchString(name) {
		return ""
	}
	var s, e = -1, -1
	for d := filepath.Dir(p); d != filepath.Dir(d); d = filepath.Dir(d) {
		v := filepath.Base(d)
		if strings.EqualFold(v, "specials") {
			s = 0
			break
		}
		if m := season.FindStringSubmatch(v); m != nil {
			s, _ = strconv.Atoi(m[1])
			break
		}
	}
	matches := full.FindAllStringSubmatch(name, -1)
	if len(matches) > 1 {
		return ""
	}
	if len(matches) == 1 {
		m := matches[0]
		st, _ := strconv.Atoi(m[1] + m[3])
		if s >= 0 && s != st {
			return ""
		}
		s = st
		e, _ = strconv.Atoi(m[2] + m[4])
		if rest := strings.TrimPrefix(name, name[:strings.Index(name, m[0])+len(m[0])-1]); full.MatchString(rest) || episode.MatchString(rest) {
			return ""
		}
	} else if s >= 0 {
		mm := episode.FindAllStringSubmatch(name, -1)
		if len(mm) == 1 {
			e, _ = strconv.Atoi(mm[0][1])
		} else if len(mm) == 0 {
			if m := simple.FindStringSubmatch(name); m != nil {
				e, _ = strconv.Atoi(m[1])
			}
		}
	}
	if s < 0 || e < 0 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", s, e)
}
func Media(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp4", ".mkv", ".mov", ".avi", ".m4v", ".ts", ".m2ts", ".webm", ".mpg", ".mpeg", ".wmv", ".flv":
		return true
	}
	return false
}
func List(root, dir string) ([]string, error) {
	if e := storage.Safe(root, dir); e != nil {
		return nil, e
	}
	var paths []string
	e := filepath.WalkDir(dir, func(p string, f fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if f.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("Link in Auswahl gesperrt %s", p)
		}
		if len(paths) >= 10000 {
			return fmt.Errorf("Auswahl auf 10.000 Dateien begrenzen")
		}
		if f.IsDir() {
			return nil
		}
		if !f.Type().IsRegular() {
			return nil
		}
		if Media(p) {
			paths = append(paths, p)
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".vob", ".iso", ".mxf", ".rmvb", ".ogm", ".divx", ".mka", ".m4a", ".m2v":
			paths = append(paths, p)
		}
		return nil
	})
	if e == nil && len(paths) == 0 {
		e = fmt.Errorf("Keine unterstützten Medien in %s", dir)
	}
	return paths, e
}

type Pair struct {
	A, B, Key, Reason  string
	OptionsA, OptionsB []string
}

func Match(a, b []string, movie bool) []Pair {
	groups := map[string]*Pair{}
	for i, paths := range [][]string{a, b} {
		for _, p := range paths {
			k := Episode(p)
			if movie {
				k = "Film"
			}
			if !Media(p) {
				k = ""
			}
			if groups[k] == nil {
				groups[k] = &Pair{Key: k}
			}
			g := groups[k]
			if i == 0 {
				g.OptionsA = append(g.OptionsA, p)
			} else {
				g.OptionsB = append(g.OptionsB, p)
			}
		}
	}
	var keys []string
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var result []Pair
	for _, k := range keys {
		g := groups[k]
		if len(g.OptionsA) == 1 {
			g.A = g.OptionsA[0]
		}
		if len(g.OptionsB) == 1 {
			g.B = g.OptionsB[0]
		}
		switch {
		case k == "":
			g.Reason = "Nummer mehrdeutig, Mehrfachfolge oder Format nicht unterstützt"
		case len(g.OptionsA) == 0 || len(g.OptionsB) == 0:
			g.Reason = "Gegenstück fehlt"
		case g.A == "" || g.B == "":
			g.Reason = "Mehrere Kandidaten. Dateien einzeln zuordnen"
		}
		result = append(result, *g)
	}
	return result
}
func Destination(root, source, selected, a string, movie bool) string {
	base := filepath.Base(a)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	parent := filepath.Dir(selected)
	if source == selected {
		parent = source
	}
	if movie && a == selected {
		parent = filepath.Dir(filepath.Dir(a))
		if filepath.Dir(a) == source {
			return filepath.Join(root, stem, stem+".mkv")
		}
	} else if !movie && season.MatchString(filepath.Base(selected)) && parent != source {
		parent = filepath.Dir(parent)
	}
	rel, _ := filepath.Rel(parent, filepath.Dir(a))
	if movie && rel == "." {
		rel = stem
	}
	return filepath.Join(root, rel, stem+".mkv")
}
