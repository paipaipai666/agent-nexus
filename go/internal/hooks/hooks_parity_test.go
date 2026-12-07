package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

func newHookManager(t *testing.T) (*Manager, string, string) {
	t.Helper()
	home := t.TempDir()
	workspace := t.TempDir()
	cfg := config.Default()
	cfg.TracesDir = t.TempDir()
	cfg.HooksEnabled = true
	cfg.HookTrust = "strict"
	cfg.HooksJournal = true
	return NewManager(&cfg, home, workspace), home, workspace
}

func TestDiscoverReportsMalformedEntries(t *testing.T) {
	manager, home, _ := newHookManager(t)
	mustWrite(t, filepath.Join(home, "hooks.yaml"), "hooks: [\n")
	loaded, errors := manager.Discover(true)
	if len(loaded) != 0 {
		t.Fatalf("loaded malformed hooks: %+v", loaded)
	}
	if len(errors) != 1 || !strings.Contains(errors[0], "invalid YAML") {
		t.Fatalf("errors: %v", errors)
	}

	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_start
  - command: "echo hi"
`)
	_, errors = manager.Discover(true)
	if len(errors) != 2 || !strings.Contains(errors[0], "requires event and command") {
		t.Fatalf("expected per-entry errors, got %v", errors)
	}
}

func TestDiscoverDisabledHooks(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HooksEnabled = false
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_start
    command: "echo hi"
`)
	loaded, errors := manager.Discover(true)
	if len(errors) != 0 || len(loaded) != 0 {
		t.Fatalf("disabled hooks loaded: %+v %v", loaded, errors)
	}
}

func TestDiscoverOrderAndSources(t *testing.T) {
	manager, home, workspace := newHookManager(t)
	manager.Config.Hooks = []config.HookConfig{
		{Event: "agent_start", Command: "echo config", Enabled: true},
	}
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_start
    command: "echo user"
`)
	mustWrite(t, filepath.Join(workspace, ".agentnexus", "hooks.yaml"), `hooks:
  - event: agent_start
    command: "echo project"
`)
	loaded, errors := manager.Discover(true)
	if len(errors) != 0 {
		t.Fatalf("errors: %v", errors)
	}
	var sources []string
	for _, hook := range loaded {
		sources = append(sources, hook.Source+":"+hook.Config.Command)
	}
	want := []string{"config:echo config", "user:echo user", "project:echo project"}
	if strings.Join(sources, ",") != strings.Join(want, ",") {
		t.Fatalf("sources %v want %v", sources, want)
	}
	if loaded[1].Config.Timeout != 10 || loaded[1].Config.OnFailure != "warn" {
		t.Fatalf("defaults not applied: %+v", loaded[1].Config)
	}
	if loaded[2].Trusted {
		t.Fatalf("strict project hook should start untrusted")
	}

	manager.Config.HookTrust = "bypass"
	bypassed, _ := manager.Discover(false)
	if len(bypassed) != 3 || !bypassed[2].Trusted {
		t.Fatalf("bypass trust failed: %+v", bypassed)
	}
}

func TestFingerprintAndTrustLifecycle(t *testing.T) {
	manager, _, _ := newHookManager(t)
	first := fingerprintFor("p", config.HookConfig{Event: "e", Command: "a"})
	second := fingerprintFor("p", config.HookConfig{Event: "e", Command: "b"})
	if first == second {
		t.Fatalf("fingerprints collide")
	}
	if err := manager.Approve(second); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if err := manager.Approve(first); err != nil {
		t.Fatalf("approve second: %v", err)
	}
	if got := manager.TrustedFingerprints(); len(got) != 2 || got[0] > got[1] {
		t.Fatalf("trusted not sorted: %v", got)
	}
	if err := manager.Revoke(first); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if got := manager.TrustedFingerprints(); len(got) != 1 || got[0] != second {
		t.Fatalf("revoke failed: %v", got)
	}
}

func TestHookMatcherFiltersByPayloadName(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HookTrust = "bypass"
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: user_prompt_submit
    matcher: "^bash$"
    command: "echo ok"
`)
	matched := manager.Run("user_prompt_submit", map[string]any{"name": "bash", "session_id": "s"})
	if len(matched.Records) != 1 || matched.Records[0].Outcome != "ok" {
		t.Fatalf("matched records: %+v", matched.Records)
	}
	skipped := manager.Run("user_prompt_submit", map[string]any{"name": "read"})
	if len(skipped.Records) != 0 {
		t.Fatalf("matcher should skip: %+v", skipped.Records)
	}
	otherEvent := manager.Run("agent_start", map[string]any{"name": "bash"})
	if len(otherEvent.Records) != 0 {
		t.Fatalf("event filter failed: %+v", otherEvent.Records)
	}
}

func TestHookExitTwoOnlyBlocksInterceptableEvents(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HookTrust = "bypass"
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_end
    command: "exit 2"
`)
	result := manager.Run("agent_end", map[string]any{})
	if result.Blocked {
		t.Fatalf("agent_end must not block")
	}
	if len(result.Records) != 1 || result.Records[0].Outcome != "blocked" {
		t.Fatalf("records: %+v", result.Records)
	}
}

func TestHookContextOutputIsCaptured(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HookTrust = "bypass"
	command := filepath.Join(home, "emit_context.sh")
	mustWrite(t, command, "#!/bin/sh\necho '{\"context\":\"ctx\"}'\n")
	if err := os.Chmod(command, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if runtime.GOOS == "windows" {
		command = filepath.Join(home, "emit_context.bat")
		mustWrite(t, command, "@echo {\"context\":\"ctx\"}\n")
	}
	mustWrite(t, filepath.Join(home, "hooks.yaml"), "hooks:\n  - event: user_prompt_submit\n    command: '"+command+"'\n")
	result := manager.Run("user_prompt_submit", map[string]any{})
	if result.Context != "ctx" {
		t.Fatalf("context %q records %+v", result.Context, result.Records)
	}
}

func TestHookTimeoutIsRecorded(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HookTrust = "bypass"
	command := "sleep 5"
	if runtime.GOOS == "windows" {
		command = "ping -n 6 127.0.0.1"
	}
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_start
    command: "`+command+`"
    timeout: 0.2
`)
	result := manager.Run("agent_start", map[string]any{})
	if len(result.Records) != 1 || result.Records[0].Outcome != "timeout" {
		t.Fatalf("records: %+v", result.Records)
	}
}

func TestJournalPersistsNewestFirstAndLimits(t *testing.T) {
	manager, home, _ := newHookManager(t)
	manager.Config.HookTrust = "bypass"
	mustWrite(t, filepath.Join(home, "hooks.yaml"), `hooks:
  - event: agent_start
    command: "echo one"
`)
	manager.Run("agent_start", map[string]any{})
	manager.Run("agent_start", map[string]any{})

	journalPath := filepath.Join(manager.Config.TracesDir, "hooks.jsonl")
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("journal not written: %v", err)
	}
	latest := manager.Journal(1)
	if len(latest) != 1 || latest[0].Event != "agent_start" {
		t.Fatalf("journal limit: %+v", latest)
	}
	if limit := manager.Journal(10); len(limit) != 2 {
		t.Fatalf("journal size %d", len(limit))
	}
}

func TestScrubbedEnvKeepsOnlyAllowedAndAgentnexus(t *testing.T) {
	t.Setenv("AGENTNEXUS_TEST_TOKEN", "abc")
	t.Setenv("AGENTNEXUS_UNRELATED_SECRET", "def")
	t.Setenv("NEXUS_SECRET_NOT_ALLOWED", "ghi")
	env := scrubbedEnv()
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "AGENTNEXUS_TEST_TOKEN=abc") {
		t.Fatalf("agentnexus env dropped")
	}
	if strings.Contains(joined, "NEXUS_SECRET_NOT_ALLOWED") {
		t.Fatalf("secret env leaked")
	}
}
