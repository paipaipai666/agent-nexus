package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/store"
)

func TestReflectionRespectsWorkspaceAndEvidence(t *testing.T) {
	r, err := NewRuntime(portRuntimeConfig(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t.Chdir(t.TempDir())
	a, err := r.CreateSession("", "", ".")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.CreateSession("", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Session{a, b} {
		for i := 0; i < 5; i++ {
			if _, err := s.Toolkit.MemorySave(map[string]any{"content": fmt.Sprintf("note-%s-%d", s.ID, i), "category": "note"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.ReflectionLLM = func(prompt string) (string, error) {
		if strings.Contains(prompt, b.ID) || !strings.Contains(prompt, a.ID) {
			t.Error("mixed reflection sources")
		}
		return `{"patterns":[{"content":"only apply in workspace A","scope":"project","source_ids":[1,3]},{"content":"foreign proposal","scope":"user","source_ids":[6]}]}`, nil
	}
	result := r.ReflectMemory(7, 50)
	if result["memories_reviewed"] != 5 || result["patterns_proposed"] != 1 {
		t.Fatalf("unexpected reflection: %v", result)
	}
	pending, err := a.Memory.LongTerm.ListPending("", 10)
	if err != nil || len(pending) != 1 || pending[0]["workspace_path"] != a.Workspace || pending[0]["scope"] != "project" || pending[0]["source_ids"] != "[1,3]" {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
}

func TestWorkspaceBoundSessionAndHistory(t *testing.T) {
	cfg := portRuntimeConfig(t, nil)
	r, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, b := t.TempDir(), t.TempDir()
	session, err := r.CreateSession("", "", a)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.RestoreSession(session.ID, b); err == nil || got != nil {
		t.Error("cached session accepted a different workspace")
	}
	for i, q := range []string{"needle-visible", "needle-undone"} {
		if err := session.Version.SaveTurn(q, "ok", store.CompletedTurn{RunID: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := session.Undo(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.DataDir, "history")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.jsonl"), []byte(`{"i":1,"content":"needle-foreign"}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := session.Toolkit.HistorySearch(map[string]any{"query": "needle"})
	text := fmt.Sprint(result)
	if err != nil || !strings.Contains(text, "needle-visible") || strings.Contains(text, "needle-undone") || strings.Contains(text, "needle-foreign") {
		t.Errorf("history=%s err=%v", text, err)
	}
	r.Close()
	next, err := NewRuntime(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if got, err := next.RestoreSession(session.ID, b); err == nil || got != nil {
		t.Error("cold restore accepted another workspace")
	}
	if got, err := next.RestoreSession(session.ID, ""); err != nil || got.Workspace != session.Workspace {
		t.Fatalf("workspace changed on restore: %v %v", got, err)
	}
}
