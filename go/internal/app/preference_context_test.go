package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/memory"
)

func TestPreferenceOnWireAndNotInTimeline(t *testing.T) {
	if db := os.Getenv("NEXUS_TEST_PREFERENCE_DB"); db != "" {
		cfg := portRuntimeConfig(t, nil)
		cfg.MemoryDBPath = db
		r, err := NewRuntime(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		s := portSession(t, r, os.Getenv("NEXUS_TEST_WORKSPACE"))
		for scope, body := range map[string]string{"user": "globalAlpha", "workspace": "privateBeta"} {
			if _, err := s.Memory.Preferences.Set(memory.Preference{Scope: scope, Key: "reply.language", Body: body}); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests <- string(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		portSSEContent(w, "Done with this task")
	}))
	defer server.Close()
	r := portAppRuntime(t, server.URL, "mock")
	workspace := t.TempDir()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPreferenceOnWireAndNotInTimeline$")
	cmd.Env = append(os.Environ(), "NEXUS_TEST_PREFERENCE_DB="+r.Config.MemoryDBPath, "NEXUS_TEST_WORKSPACE="+workspace)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write in separate process: %v %s", err, out)
	}
	r.Close()
	next, err := NewRuntime(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	run := func(session *Session) string {
		t.Helper()
		result := session.RunTurn(t.Context(), "do this task", "", "", nil, func(string, map[string]any) {})
		if result.Status != "finished" {
			t.Fatalf("run: %+v", result)
		}
		if len(requests) != 1 {
			t.Fatalf("model requests %d", len(requests))
		}
		return <-requests
	}
	a := portSession(t, next, workspace)
	req := run(a)
	if strings.Count(req, "privateBeta") != 1 || strings.Contains(req, "globalAlpha") {
		t.Error("missing workspace override")
	}
	snap, err := next.MemoryStore.LatestSnapshot(a.ID)
	if err != nil || strings.Contains(fmt.Sprint(snap), "privateBeta") || !strings.Contains(fmt.Sprint(snap), "私人偏好") {
		t.Errorf("unexpected snapshot or missing omission marker: %v", err)
	}
	b := portSession(t, next, t.TempDir())
	req = run(b)
	if strings.Count(req, "globalAlpha") != 1 || strings.Contains(req, "privateBeta") {
		t.Error("incorrect global preference")
	}
	b.Memory.SetAccess(false, false)
	if strings.Contains(run(b), "globalAlpha") {
		t.Error("paused memory still injected")
	}
}

func TestPreferenceOriginUsesActualTurn(t *testing.T) {
	r := portAppRuntime(t, portMockLLM(t, "ok"), "mock")
	s := portSession(t, r, t.TempDir())
	s.Agent.ContextRecorder = func(_ int, _ []domain.Message) {
		if _, err := s.Toolkit.MemorySave(map[string]any{"content": "用中文", "category": "preference", "key": "reply.language", "run_id": "invented"}); err != nil {
			t.Fatal(err)
		}
	}
	result := s.RunTurn(t.Context(), "read this?", "", "", nil, nil)
	var origin string
	if err := r.MemoryStore.DB.QueryRow(`SELECT metadata_json FROM long_term_memories WHERE session_id=? AND category='preference'`, s.ID).Scan(&origin); err != nil || !strings.Contains(origin, result.RunID) || strings.Contains(origin, "invented") {
		t.Fatalf("missing turn %q in %q: %v", result.RunID, origin, err)
	}
}

func TestNewestProjectDecisionFitsBudget(t *testing.T) {
	r := portAppRuntime(t, "http://example.invalid", "mock")
	s := portSession(t, r, t.TempDir())
	lines := strings.Repeat("- [memo] "+strings.Repeat("中", 100)+"\n", 200) + "- [decision] latestFix\n"
	if err := os.WriteFile(filepath.Join(s.Memory.Project.Root, "MEMORY.md"), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	text := s.Memory.InitSession("")
	if !strings.Contains(text, "latestFix") || len(text) > 4096 || memory.CountTokens(text) > 1024 {
		t.Fatalf("missing latest or oversized bytes=%d tokens=%d", len(text), memory.CountTokens(text))
	}
}
