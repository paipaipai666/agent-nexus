package security

import (
	"os"
	"path/filepath"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/hooks"
)

func writeProjectHook(t *testing.T, workspace, command string) {
	t.Helper()
	dir := filepath.Join(workspace, ".agentnexus")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir hooks dir: %v", err)
	}
	body := "hooks:\n  - event: before_tool_call\n    command: \"" + command + "\"\n    timeout: 5\n"
	if err := os.WriteFile(filepath.Join(dir, "hooks.yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write hooks: %v", err)
	}
}

func newHookManager(t *testing.T, trust string) (*hooks.Manager, config.Config, string) {
	t.Helper()
	cfg := config.Default()
	cfg.HookTrust = trust
	cfg.HooksJournal = false
	home := t.TempDir()
	workspace := t.TempDir()
	return hooks.NewManager(&cfg, home, workspace), cfg, workspace
}

func TestProjectHooksRequireExplicitTrust(t *testing.T) {
	manager, _, workspace := newHookManager(t, "strict")
	writeProjectHook(t, workspace, "exit 2")

	loaded, errors := manager.Discover(false)
	if len(errors) != 0 {
		t.Fatalf("discover errors: %v", errors)
	}
	if len(loaded) != 0 {
		t.Fatalf("untrusted project hook was loaded: %+v", loaded)
	}

	loaded, _ = manager.Discover(true)
	if len(loaded) != 1 {
		t.Fatalf("expected untrusted hook entry, got %+v", loaded)
	}
	if loaded[0].Trusted {
		t.Fatal("fresh project hook must not be trusted")
	}
	if loaded[0].Fingerprint == "" {
		t.Fatal("missing fingerprint")
	}

	if err := manager.Approve(loaded[0].Fingerprint); err != nil {
		t.Fatalf("approve: %v", err)
	}
	loaded, _ = manager.Discover(false)
	if len(loaded) != 1 || !loaded[0].Trusted {
		t.Fatalf("approved hook not trusted: %+v", loaded)
	}
}

func TestApprovedHookCanBlockAndRevokedHookIsIgnored(t *testing.T) {
	manager, _, workspace := newHookManager(t, "strict")
	writeProjectHook(t, workspace, "exit 2")

	loaded, _ := manager.Discover(true)
	if len(loaded) != 1 {
		t.Fatalf("discover: %+v", loaded)
	}
	if err := manager.Approve(loaded[0].Fingerprint); err != nil {
		t.Fatalf("approve: %v", err)
	}

	result := manager.Run("before_tool_call", map[string]any{"name": "dangerous_tool"})
	if !result.Blocked {
		t.Fatalf("exit 2 hook did not block: %+v", result.Records)
	}
	if result.Reason == "" {
		t.Fatal("blocked hook did not report a reason")
	}

	if err := manager.Revoke(loaded[0].Fingerprint); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if again, _ := manager.Discover(false); len(again) != 0 {
		t.Fatalf("revoked hook still trusted: %+v", again)
	}
	result = manager.Run("before_tool_call", map[string]any{"name": "dangerous_tool"})
	if result.Blocked {
		t.Fatal("revoked hook still executed")
	}
}

func TestModifyingApprovedHookInvalidatesTrust(t *testing.T) {
	manager, _, workspace := newHookManager(t, "strict")
	writeProjectHook(t, workspace, "exit 2")

	loaded, _ := manager.Discover(true)
	if len(loaded) != 1 {
		t.Fatalf("discover: %+v", loaded)
	}
	if err := manager.Approve(loaded[0].Fingerprint); err != nil {
		t.Fatalf("approve: %v", err)
	}

	writeProjectHook(t, workspace, "exit 0")
	if after, _ := manager.Discover(false); len(after) != 0 {
		t.Fatalf("modified project hook kept old trust: %+v", after)
	}
}

func TestHookTrustBypassLoadsProjectHooks(t *testing.T) {
	manager, _, workspace := newHookManager(t, "bypass")
	writeProjectHook(t, workspace, "exit 0")

	loaded, _ := manager.Discover(false)
	if len(loaded) != 1 || !loaded[0].Trusted {
		t.Fatalf("bypass trust did not load project hook: %+v", loaded)
	}
}

func TestDisabledHooksAreNotDiscovered(t *testing.T) {
	manager, cfg, workspace := newHookManager(t, "strict")
	cfg.HooksEnabled = false
	manager.Config.HooksEnabled = false
	writeProjectHook(t, workspace, "exit 0")

	loaded, _ := manager.Discover(true)
	if len(loaded) != 0 {
		t.Fatalf("disabled hooks were discovered: %+v", loaded)
	}
}
