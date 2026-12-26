package jobs

import (
	"encoding/json"
	"fmt"
	"strings"
	"trackshift/internal/media"
)

func season(j Job) string { p, _, _ := strings.Cut(j.Pair.Key, "E"); return p }
func profile(a, b media.Source) string {
	return fmt.Sprintf("%s/%d/%s:%s/%d/%s/%s", a.Video.Codec, a.Video.Width, a.Video.Avg, b.Video.Codec, b.Video.Width, b.Video.Avg, b.Audio.Codec)
}
func (en *Engine) learn(j Job, ok bool) error {
	_, e := en.db.Exec("INSERT OR REPLACE INTO history VALUES(?,?,?,?,?,?,?,?)", j.ID, j.Series, season(j), j.Profile, j.Result.Offset, j.Manual || j.Mode != "", ok, encode(j))
	return e
}
func (en *Engine) Reset() error { _, e := en.db.Exec("DELETE FROM history"); return e }
func (en *Engine) hint(j Job) []int64 {
	rows, e := en.db.Query("SELECT series,season,profile,offset,manual,ok,details FROM history ORDER BY rowid DESC LIMIT 300")
	if e != nil {
		return nil
	}
	defer rows.Close()
	type stat struct {
		wins, weight int
		value        int64
	}
	buckets := [4]map[int64]stat{}
	for i := range buckets {
		buckets[i] = map[int64]stat{}
	}
	n := 0
	for rows.Next() {
		var series, s, p string
		var offset int64
		var manual, ok bool
		var data []byte
		if rows.Scan(&series, &s, &p, &offset, &manual, &ok, &data) != nil {
			continue
		}
		var prev Job
		if json.Unmarshal(data, &prev) != nil {
			continue
		}
		weight := max(1, 10-n/4)
		n++
		if manual {
			weight = (weight + 1) / 2
		}
		for i, yes := range []bool{!j.Movie && series == j.Series && s == season(j), !j.Movie && series == j.Series, p == j.Profile, true} {
			if !yes {
				continue
			}
			update := func(v int64, win bool) {
				k := v / 20000
				x := buckets[i][k]
				if win {
					x.wins++
					x.weight += weight
					x.value = v
				} else {
					x.weight -= weight
				}
				buckets[i][k] = x
			}
			if ok && prev.Result.Class != "drift" {
				update(offset, true)
			}
			for _, v := range prev.Result.Tried {
				if !ok || v/20000 != offset/20000 {
					update(v, false)
				}
			}
		}
	}
	for _, b := range buckets {
		var best, second stat
		for _, x := range b {
			if x.weight > best.weight {
				second = best
				best = x
			} else if x.weight > second.weight {
				second = x
			}
		}
		if best.wins >= 2 && best.weight > second.weight*2 && best.weight >= 4 {
			return []int64{best.value}
		}
	}
	return nil
}
