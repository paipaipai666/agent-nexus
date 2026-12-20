package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBackendLifecycle(t *testing.T) {
	name := "agentnexus"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, err := filepath.Abs(filepath.Join("build", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); os.IsNotExist(err) {
		t.Skip("build the companion backend first")
	}
	b := newBackend(exe, t.TempDir())
	t.Cleanup(b.close)
	first, err := b.Start()
	if err != nil || first.Port == 0 || first.Token == "" {
		t.Fatalf("start failed: %v", err)
	}
	probe := func(path string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		b.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Fatalf("%s returned %d, want %d", path, w.Code, want)
		}
	}
	probe("/alive", 200)
	probe("/api/ws/agent/no-session", 401)
	probe("/api/runtime/shutdown", 403)
	second, err := b.Restart()
	if err != nil || second.Token == first.Token {
		t.Fatalf("restart failed: %v", err)
	}
	probe("/alive", 200)
	b.close()
	probe("/alive", 503)
	if _, err := b.Restart(); err == nil {
		t.Fatal("restarted after closing the app")
	}
}
