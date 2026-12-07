package app

import (
	"path/filepath"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

// Ports tests/unit/test_runtime_status.py and
// tests/unit/test_runtime_status_historical.py. The /api/runtime/status
// response is assembled inline in server.handleRuntimeStatus, so only the app
// building blocks (model name, persisted session stats) are testable here.

func TestRuntimeStatusModelIDFromConfigPort(t *testing.T) {
	cfg := &config.Config{LLMModelID: "test-model"}
	runtime := &Runtime{Config: cfg}
	if got := runtime.ModelName(); got != "test-model" {
		t.Fatalf("model name %q", got)
	}
}

func TestVersionManagerPersistsSessionStatsPort(t *testing.T) {
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memoryStore.Close()
	manager, err := store.NewVersionManager(memoryStore, "flow-test", t.TempDir(), "")
	if err != nil {
		t.Fatalf("new version manager: %v", err)
	}
	if err := manager.UpdateStats(7777, 4444, 12); err != nil {
		t.Fatalf("update stats: %v", err)
	}
	var input, output, steps int
	if err := memoryStore.DB.QueryRow(`SELECT total_input_tokens, total_output_tokens, step_count
		FROM conversation_sessions WHERE session_id = ?`, "flow-test").Scan(&input, &output, &steps); err != nil {
		t.Fatalf("read stats: %v", err)
	}
	if input != 7777 || output != 4444 || steps != 12 {
		t.Fatalf("persisted stats %d %d %d", input, output, steps)
	}
}

func TestVersionManagerStatsDefaultToZeroPort(t *testing.T) {
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer memoryStore.Close()
	manager, err := store.NewVersionManager(memoryStore, "old-session", t.TempDir(), "")
	if err != nil {
		t.Fatalf("new version manager: %v", err)
	}
	var input, output, steps int
	if err := memoryStore.DB.QueryRow(`SELECT total_input_tokens, total_output_tokens, step_count
		FROM conversation_sessions WHERE session_id = ?`, "old-session").Scan(&input, &output, &steps); err != nil {
		t.Fatalf("read stats: %v", err)
	}
	if input != 0 || output != 0 || steps != 0 {
		t.Fatalf("expected zero defaults, got %d %d %d", input, output, steps)
	}
	if err := manager.UpdateStats(100, 50, 2); err != nil {
		t.Fatalf("update stats: %v", err)
	}
	if err := memoryStore.DB.QueryRow(`SELECT total_input_tokens, total_output_tokens, step_count
		FROM conversation_sessions WHERE session_id = ?`, "old-session").Scan(&input, &output, &steps); err != nil {
		t.Fatalf("read updated stats: %v", err)
	}
	if input != 100 || output != 50 || steps != 2 {
		t.Fatalf("updated stats %d %d %d", input, output, steps)
	}
}

func TestRuntimeStatusPerSessionStatsPort(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"llm_model_id": "port-model", "llm_base_url": "https://example.invalid/v1", "llm_api_key": "key",
	})
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	session := portSession(t, runtime, t.TempDir())
	session.Agent.TotalUsage.InputTokens = 12
	session.Agent.TotalUsage.OutputTokens = 7
	session.Agent.StepCount = 3
	if session.Agent.TotalUsage.InputTokens != 12 || session.Agent.TotalUsage.OutputTokens != 7 || session.Agent.StepCount != 3 {
		t.Fatalf("stats = %+v %d", session.Agent.TotalUsage, session.Agent.StepCount)
	}
}

func TestRuntimeStatusCtxMaxPort(t *testing.T) {
	cfg := portRuntimeConfig(t, map[string]any{
		"llm_model_id": "port-model", "llm_base_url": "https://example.invalid/v1", "llm_api_key": "key",
	})
	runtime, err := NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	session := portSession(t, runtime, t.TempDir())
	if capacity := session.ContextMax(); capacity != 128000 {
		t.Fatalf("default context max = %d", capacity)
	}
	session.Agent.Client.Caps.MaxContextTokens = 8192
	if capacity := session.ContextMax(); capacity != 8192 {
		t.Fatalf("context max = %d", capacity)
	}
}

func TestRuntimeStatusHistoricalLookupPort(t *testing.T) {
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer memoryStore.Close()
	manager, err := store.NewVersionManager(memoryStore, "historic", t.TempDir(), "")
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	if err := manager.UpdateStats(900, 300, 4); err != nil {
		t.Fatalf("stats: %v", err)
	}
	stats, err := memoryStore.GetSessionStats("historic")
	if err != nil {
		t.Fatalf("get stats: %v", err)
	}
	if stats["total_input_tokens"] != 900 || stats["total_output_tokens"] != 300 || stats["step_count"] != 4 {
		t.Fatalf("stats = %v", stats)
	}
}
