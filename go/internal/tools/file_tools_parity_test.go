package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileWriteCreateReadOverwriteFlow(t *testing.T) {
	toolkit, workspace := newTestToolkit(t)
	created, err := toolkit.FileWrite(map[string]any{"path": "plan.txt", "content": "version 1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result := created.(map[string]any)
	if result["status"] != "ok" || result["changed"] != true {
		t.Fatalf("create result: %+v", result)
	}
	if message, _ := result["message"].(string); !strings.Contains(message, "已创建") || !strings.Contains(message, "version=") {
		t.Fatalf("create message %q", message)
	}
	content, err := toolkit.FileRead(map[string]any{"path": "plan.txt"})
	if err != nil || !strings.Contains(content.(string), "version 1") {
		t.Fatalf("read: %v %v", content, err)
	}

	conflict, err := toolkit.FileWrite(map[string]any{
		"path": "plan.txt", "content": "replaced", "mode": "overwrite", "expected_version": "wrong",
	})
	if err != nil {
		t.Fatalf("conflict write: %v", err)
	}
	conflictResult := conflict.(map[string]any)
	if conflictResult["status"] != "error" || conflictResult["error_code"] != "version_conflict" {
		t.Fatalf("conflict result: %+v", conflictResult)
	}
	raw, _ := os.ReadFile(filepath.Join(workspace, "plan.txt"))
	if string(raw) != "version 1" {
		t.Fatalf("stale write changed file: %q", raw)
	}

	version := fingerprintFile(filepath.Join(workspace, "plan.txt"))
	updated, err := toolkit.FileWrite(map[string]any{
		"path": "plan.txt", "content": "updated", "mode": "overwrite", "expected_version": version,
	})
	if err != nil || updated.(map[string]any)["status"] != "ok" {
		t.Fatalf("versioned overwrite: %v %v", updated, err)
	}
	raw, _ = os.ReadFile(filepath.Join(workspace, "plan.txt"))
	if strings.TrimSpace(string(raw)) != "updated" {
		t.Fatalf("overwrite content %q", raw)
	}
}

func TestFileWriteCreateRefusesExistingFile(t *testing.T) {
	toolkit, _ := newTestToolkit(t)
	if _, err := toolkit.FileWrite(map[string]any{"path": "exists.txt", "content": "first"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	value, err := toolkit.FileWrite(map[string]any{"path": "exists.txt", "content": "second"})
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	result := value.(map[string]any)
	if result["status"] != "error" || result["error_code"] != "file_exists" {
		t.Fatalf("create mode should refuse existing: %+v", result)
	}
	if message, _ := result["message"].(string); !strings.Contains(message, "已存在") {
		t.Fatalf("message %q", message)
	}
}

func TestFileWriteHasNoRollbackBackup(t *testing.T) {
	toolkit, workspace := newTestToolkit(t)
	target := filepath.Join(workspace, "no_backup.txt")
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if _, err := toolkit.FileWrite(map[string]any{"path": "no_backup.txt", "content": "replaced", "mode": "overwrite"}); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	raw, _ := os.ReadFile(target)
	if strings.TrimSpace(string(raw)) != "replaced" {
		t.Fatalf("content %q", raw)
	}
	matches, err := filepath.Glob(filepath.Join(workspace, "*.bak"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("unexpected backup files: %v %v", matches, err)
	}
}

func TestFileReadDoesNotModifyMtime(t *testing.T) {
	toolkit, workspace := newTestToolkit(t)
	target := filepath.Join(workspace, "stable.txt")
	if err := os.WriteFile(target, []byte("content"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	for range 3 {
		if _, err := toolkit.FileRead(map[string]any{"path": "stable.txt"}); err != nil {
			t.Fatalf("read: %v", err)
		}
	}
	after, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("mtime changed: %v -> %v", before.ModTime(), after.ModTime())
	}
}

func TestFileWriteAppendRequiresExistingFile(t *testing.T) {
	toolkit, _ := newTestToolkit(t)
	value, err := toolkit.FileWrite(map[string]any{"path": "absent.txt", "content": "x", "mode": "append"})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	result := value.(map[string]any)
	if result["status"] != "error" || result["error_code"] != "file_missing" {
		t.Fatalf("append result: %+v", result)
	}
}
