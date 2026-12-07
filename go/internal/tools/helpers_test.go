package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

func configForToolTests() *config.Config {
	cfg := config.Default()
	cfg.ShellExecutionBackend = "local_unsafe"
	return &cfg
}

func newTestTodoList(t *testing.T) *TodoList {
	t.Helper()
	memory, err := store.OpenMemory(t.TempDir() + "/memory.db")
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	t.Cleanup(func() { memory.Close() })
	list, err := NewTodoList(memory.DB, "session")
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}
	return list
}

func writeFileForTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func shellCat(name string) string {
	if runtime.GOOS == "windows" {
		return "type " + name
	}
	return "cat " + name
}
