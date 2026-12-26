package jobs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"trackshift/internal/media"
	"trackshift/internal/storage"
)

func TestThroughput(t *testing.T) {
	if os.Getenv("TRACKSHIFT_BENCH") != "1" {
		t.Skip("TRACKSHIFT_BENCH=1")
	}
	for _, overlap := range []bool{false, true} {
		func() {
			en, r, _ := setup(t)
			defer en.Close()
			c := en.Config()
			c.Overlap = overlap
			if e := en.Configure(c); e != nil {
				t.Fatal(e)
			}
			for i := 1; i <= 3; i++ {
				makeVideos(t, r, i)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			start := time.Now()
			if _, e := en.Submit(r.A, r.B, false); e != nil {
				t.Fatal(e)
			}
			all, _ := en.List()
			en.Run(ctx)
			for _, j := range all {
				waitJob(t, en, j.ID, "completed")
			}
			t.Logf("overlap=%v three jobs=%v", overlap, time.Since(start))
			all, _ = en.List()
			for _, j := range all {
				t.Log(j.Times)
			}
			path := filepath.Join(r.Archive, all[0].ID, "video-source", filepath.Base(all[0].Pair.A))
			stamp, e := storage.Identify(path)
			if e != nil {
				t.Fatal(e)
			}
			for _, k := range []string{"empty", "cached"} {
				start = time.Now()
				if _, e = en.probe(ctx, media.Tool{Threads: 2}, path, stamp); e != nil {
					t.Fatal(e)
				}
				t.Log(k, "probe", time.Since(start))
			}
		}()
	}
}
