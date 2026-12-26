package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"trackshift/internal/jobs"
	"trackshift/internal/storage"
	"trackshift/web"
)

func env(key, def string) string {
	if x := os.Getenv("TS_" + key); x != "" {
		return x
	}
	return def
}
func main() {
	addr := env("LISTEN", "127.0.0.1:8080")
	if len(os.Args) == 2 && os.Args[1] == "health" {
		cl := http.Client{Timeout: 3 * time.Second}
		resp, e := cl.Get("http://" + strings.Replace(addr, "0.0.0.0", "127.0.0.1", 1) + "/healthz")
		if e != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(name); e != nil {
			log.Fatal(e)
		}
	}
	pass := env("PASSWORD", "")
	if len(pass) < 16 {
		log.Fatal("TS_PASSWORD mit mindestens 16 Zeichen setzen")
	}
	os.Unsetenv("TS_PASSWORD")
	dir := env("CONFIG", "/config")
	r := jobs.Roots{A: env("A", "/media/a"), B: env("B", "/media/b"), Series: env("SERIES", "/media/series"), Movies: env("MOVIES", "/media/movies"), Archive: env("ARCHIVE", "/media/archive")}
	for _, p := range []string{r.A, r.B, r.Series, r.Movies, r.Archive} {
		if storage.Inside(p, dir) || storage.Inside(dir, p) {
			log.Fatal("Konfiguration und Medien trennen")
		}
	}
	if e := storage.RequireDir(dir); e != nil {
		log.Fatal(e)
	}
	en, e := jobs.Open(filepath.Join(dir, "trackshift.sqlite"), r)
	if e != nil {
		log.Fatal(e)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	srv := http.Server{Addr: addr, Handler: web.New(en, pass), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	en.Run(ctx)
	go func() {
		log.Println("TrackShift", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Print(err)
			cancel()
		}
	}()
	<-ctx.Done()
	stop, done := context.WithTimeout(context.Background(), 4*time.Second)
	defer done()
	if srv.Shutdown(stop) != nil {
		srv.Close()
	}
	if e = en.Close(); e != nil {
		log.Print(e)
	}
}
