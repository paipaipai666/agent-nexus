package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileWriteCreatesInsideWorkspace(t *testing.T) {
	toolkit, workspace := newToolkit(t)

	result, err := toolkit.FileWrite(map[string]any{
		"path": "test_iso.txt", "content": "hello world", "mode": "create",
	})
	if err != nil {
		t.Fatalf("file_write: %v", err)
	}
	payload, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected result type %T", result)
	}
	message, _ := payload["message"].(string)
	if !strings.Contains(message, "已创建") {
		t.Fatalf("message %q", message)
	}
	if _, err := os.Stat(filepath.Join(workspace, "test_iso.txt")); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

func TestFileToolsRejectEscapes(t *testing.T) {
	toolkit, _ := newToolkit(t)

	_, err := toolkit.FileWrite(map[string]any{
		"path": filepath.Join("..", "outside", "escaped.txt"), "content": "leak", "mode": "create",
	})
	requirePathEscape(t, err)

	_, err = toolkit.FileRead(map[string]any{"path": filepath.Join("..", "outside.txt")})
	requirePathEscape(t, err)

	_, err = toolkit.FileList(map[string]any{"path": filepath.Join("..", "..")})
	requirePathEscape(t, err)
}

func TestFileReadOnlyReadsInsideWorkspace(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	if err := os.WriteFile(filepath.Join(workspace, "safe.txt"), []byte("safe"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	result, err := toolkit.FileRead(map[string]any{"path": "safe.txt"})
	if err != nil {
		t.Fatalf("file_read: %v", err)
	}
	if !strings.Contains(fmt.Sprint(result), "safe") {
		t.Fatalf("content missing: %v", result)
	}
}

func TestFileWriteModesAreDeterministic(t *testing.T) {
	toolkit, workspace := newToolkit(t)

	if _, err := toolkit.FileWrite(map[string]any{"path": "idempotent.txt", "content": "line1", "mode": "create"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := toolkit.FileWrite(map[string]any{"path": "idempotent.txt", "content": "\nline2", "mode": "append"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(workspace, "idempotent.txt"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "line1") || !strings.Contains(content, "line2") {
		t.Fatalf("append lost data: %q", content)
	}

	if _, err := toolkit.FileWrite(map[string]any{"path": "replace.txt", "content": "old content", "mode": "create"}); err != nil {
		t.Fatalf("create replace: %v", err)
	}
	if _, err := toolkit.FileWrite(map[string]any{"path": "replace.txt", "content": "new content", "mode": "overwrite"}); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	raw, err = os.ReadFile(filepath.Join(workspace, "replace.txt"))
	if err != nil {
		t.Fatalf("read replaced: %v", err)
	}
	if string(raw) != "new content" {
		t.Fatalf("overwrite content %q", string(raw))
	}
}

func TestFileWriteVersionConflictIsRejected(t *testing.T) {
	toolkit, _ := newToolkit(t)

	if _, err := toolkit.FileWrite(map[string]any{"path": "versioned.txt", "content": "original", "mode": "create"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := toolkit.FileWrite(map[string]any{
		"path": "versioned.txt", "content": "replaced", "mode": "overwrite",
		"expected_version": "wrong_hash",
	})
	if err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	payload, _ := result.(map[string]any)
	if message, _ := payload["message"].(string); !strings.Contains(message, "版本冲突") {
		t.Fatalf("expected version conflict, got %v", result)
	}
}

func TestFileReadIsIdempotent(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	if err := os.WriteFile(filepath.Join(workspace, "stable.txt"), []byte("stable content"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	first, err := toolkit.FileRead(map[string]any{"path": "stable.txt"})
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	second, err := toolkit.FileRead(map[string]any{"path": "stable.txt"})
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("file_read is not idempotent")
	}
}

func TestFileListHasNoSideEffects(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	if err := os.WriteFile(filepath.Join(workspace, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	first, err := toolkit.FileList(map[string]any{"path": "."})
	if err != nil {
		t.Fatalf("first list: %v", err)
	}
	second, err := toolkit.FileList(map[string]any{"path": "."})
	if err != nil {
		t.Fatalf("second list: %v", err)
	}
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("file_list is not deterministic")
	}
}

func TestFileReadRejectsOversizedFile(t *testing.T) {
	toolkit, workspace := newToolkit(t)
	path := filepath.Join(workspace, "huge.bin")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := file.Truncate(10*1024*1024 + 1); err != nil {
		file.Close()
		t.Fatalf("truncate: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	result, err := toolkit.FileRead(map[string]any{"path": "huge.bin"})
	if err != nil {
		t.Fatalf("file_read: %v", err)
	}
	if !strings.Contains(fmt.Sprint(result), "文件过大") {
		t.Fatalf("oversized file not rejected: %v", result)
	}
}

func TestShellExecCwdIsBoundedToWorkspace(t *testing.T) {
	toolkit, _ := newToolkit(t)
	toolkit.Config.ShellEnabled = true
	toolkit.Config.ShellExecutionBackend = "disabled"

	if _, err := toolkit.ShellExec(map[string]any{"command": "echo hi", "cwd": ".", "timeout": 5}); err != nil {
		t.Fatalf("inside cwd should resolve: %v", err)
	}

	_, err := toolkit.ShellExec(map[string]any{"command": "echo hi", "cwd": "..", "timeout": 5})
	requirePathEscape(t, err)
}
