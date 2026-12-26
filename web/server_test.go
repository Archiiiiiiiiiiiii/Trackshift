package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"trackshift/internal/jobs"
)

func TestAccess(t *testing.T) {
	r := jobs.Roots{A: t.TempDir(), B: t.TempDir(), Series: t.TempDir(), Movies: t.TempDir(), Archive: t.TempDir()}
	en, e := jobs.Open(filepath.Join(t.TempDir(), "state.db"), r)
	if e != nil {
		t.Fatal(e)
	}
	defer en.Close()
	pass := "test-only-not-deployed"
	h := New(en, pass)
	req := func(method, path string, auth, token bool, want int) string {
		t.Helper()
		q := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if auth {
			q.SetBasicAuth("admin", pass)
		}
		if token {
			q.Header.Set("X-TrackShift", "1")
			q.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != want {
			t.Fatalf("%s %s %d expected %d", method, path, w.Code, want)
		}
		return w.Body.String()
	}
	req("GET", "/healthz", false, false, 200)
	req("GET", "/api/config", false, false, 401)
	req("POST", "/api/action", false, true, 401)
	req("POST", "/api/config", true, false, 403)
	req("POST", "/api/action", true, true, 400)
	req("GET", "/api/browse?role=A&path=../", true, false, 400)
	req("GET", "/api/browse?role=arbitrary", true, false, 400)
	if e = os.WriteFile(filepath.Join(r.A, "Example.mkv"), []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(req("GET", "/api/browse?role=A", true, false, 200), "Example.mkv") {
		t.Fatal("missing entry")
	}
	if body := req("GET", "/api/jobs", true, false, 200); strings.TrimSpace(body) != "[]" {
		t.Fatal("browsing created job")
	}
	if !strings.Contains(req("GET", "/", true, false, 200), "TrackShift") {
		t.Fatal("embed")
	}
	req("GET", "/app.js", true, false, 200)
}
