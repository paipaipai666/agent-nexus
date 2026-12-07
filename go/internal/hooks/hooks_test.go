package hooks

import (
	"os"
	"path/filepath"
	"testing"

	"agentnexus/internal/config"
)

func TestHookDiscoveryTrustAndBlocking(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	cfg := config.Default()
	cfg.TracesDir = t.TempDir()
	cfg.HooksJournal = true
	cfgPtr := &cfg
	cfg.HooksEnabled = true
	cfg.HookTrust = "strict"
	manager := NewManager(cfgPtr, home, workspace)
	projectPath := workspace + "/.agentnexus/hooks.yaml"
	mustWrite(t, projectPath, `hooks:
  - event: user_prompt_submit
    command: "exit 2"
    timeout: 5
`)
	loaded, errors := manager.Discover(true)
	if len(errors) != 0 {
		t.Fatalf("errors: %v", errors)
	}
	if len(loaded) != 1 || loaded[0].Trusted {
		t.Fatalf("loaded: %+v", loaded)
	}
	trusted, _ := manager.Discover(false)
	if len(trusted) != 0 {
		t.Fatalf("untrusted hook should be skipped: %+v", trusted)
	}
	if err := manager.Approve(loaded[0].Fingerprint); err != nil {
		t.Fatalf("approve: %v", err)
	}
	trusted, _ = manager.Discover(false)
	if len(trusted) != 1 {
		t.Fatalf("trusted hook missing: %+v", trusted)
	}
	result := manager.Run("user_prompt_submit", map[string]any{"question": "x"})
	if !result.Blocked {
		t.Fatalf("expected block, got %+v", result)
	}
	if len(result.Records) != 1 || result.Records[0].Outcome != "blocked" {
		t.Fatalf("records: %+v", result.Records)
	}
	journal := manager.Journal(10)
	if len(journal) != 1 || journal[0].Outcome != "blocked" {
		t.Fatalf("journal: %+v", journal)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
