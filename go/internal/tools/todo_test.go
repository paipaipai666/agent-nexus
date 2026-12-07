package tools

import (
	"strings"
	"testing"

	"agentnexus/internal/store"
)

func TestTodoListPersistsAndCloses(t *testing.T) {
	dir := t.TempDir()
	memory, err := store.OpenMemory(dir + "/memory.db")
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memory.Close()

	list, err := NewTodoList(memory.DB, "session")
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}
	first := list.Add("first task")
	second := list.Add("second task")
	if first.ID != 1 || second.ID != 2 {
		t.Fatalf("ids %d %d", first.ID, second.ID)
	}
	if _, err := list.Update(first.ID, "in_progress"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := list.Update(first.ID, "done"); err != nil {
		t.Fatalf("update done: %v", err)
	}
	if _, err := list.Update(second.ID, "done"); err != nil {
		t.Fatalf("update done: %v", err)
	}
	if !list.AllDone() {
		t.Fatalf("expected all done")
	}
	if _, err := list.Update(second.ID, "invalid"); err == nil {
		t.Fatalf("expected invalid status error")
	}
	if _, err := list.Update(99, "done"); err == nil {
		t.Fatalf("expected missing item error")
	}

	reloaded, err := NewTodoList(memory.DB, "session")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(reloaded.Items) != 2 || !reloaded.AllDone() {
		t.Fatalf("reloaded items %+v", reloaded.Items)
	}
	if reloaded.Format() != list.Format() {
		t.Fatalf("format mismatch: %q vs %q", reloaded.Format(), list.Format())
	}
	if !strings.Contains(reloaded.Format(), "#1 [✓] first task") {
		t.Fatalf("format %q", reloaded.Format())
	}
}
