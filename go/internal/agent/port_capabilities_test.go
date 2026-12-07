package agent

import (
	"agentnexus/internal/capabilities"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"agentnexus/internal/agents"
	"agentnexus/internal/config"
)

func portCapabilityConfig(t *testing.T, values map[string]any) *config.Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	data := map[string]any{}
	for key, value := range values {
		data[key] = value
	}
	cfg, err := config.FromMap(data, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return cfg
}

func TestPortDetectCapabilitiesUnknownModelConservative(t *testing.T) {
	cfg := portCapabilityConfig(t, map[string]any{})
	caps := DetectCapabilities(cfg, "completely/unknown-model-v99", "https://example.com")
	if caps.SupportsToolCalling {
		t.Fatal("unknown model must not claim native tool calling")
	}
	if caps.SupportsThinking {
		t.Fatal("unknown model must not claim thinking")
	}
	if caps.MaxContextTokens != 0 {
		t.Fatalf("max context tokens = %d, want 0", caps.MaxContextTokens)
	}
	if !caps.FromDefaultFallback {
		t.Fatal("unknown model must be flagged from_default_fallback")
	}
}

func TestPortDetectCapabilitiesRespectsConfigOverride(t *testing.T) {
	cfg := portCapabilityConfig(t, map[string]any{
		"model_tool_calling": false,
		"model_thinking":     true,
	})
	caps := DetectCapabilities(cfg, "any-model", "https://api.example.com")
	if caps.SupportsToolCalling {
		t.Fatal("explicit tool-calling=false was ignored")
	}
	if !caps.SupportsThinking {
		t.Fatal("explicit thinking=true was ignored")
	}
	if caps.FromDefaultFallback {
		t.Fatal("explicit protocol configuration must clear from_default_fallback")
	}
}

func TestPortDetectCapabilitiesThinkingEffort(t *testing.T) {
	configured := portCapabilityConfig(t, map[string]any{"model_thinking_effort": "high"})
	if caps := DetectCapabilities(configured, "any-model", "https://api.example.com"); caps.ThinkingEffort != "high" {
		t.Fatalf("thinking effort = %q, want high", caps.ThinkingEffort)
	}
	fallback := portCapabilityConfig(t, map[string]any{})
	if caps := DetectCapabilities(fallback, "any-model", "https://api.example.com"); caps.ThinkingEffort != "medium" {
		t.Fatalf("default thinking effort = %q, want medium", caps.ThinkingEffort)
	}
}

func TestPortResolveContextMaxFromModelOverride(t *testing.T) {
	cfg := portCapabilityConfig(t, map[string]any{
		"llm_providers": []any{map[string]any{
			"name": "p1", "base_url": "https://x.example.com/v1", "timeout": 60,
			"models": []any{map[string]any{
				"model_id": "m1",
				"override": map[string]any{"context_length": 50_000, "supports_vision": true},
			}},
		}},
	})
	caps := DetectCapabilities(cfg, "m1", "https://x.example.com/v1")
	if caps.MaxContextTokens != 50_000 {
		t.Fatalf("max context tokens = %d, want 50000", caps.MaxContextTokens)
	}
	if !caps.SupportsVision {
		t.Fatal("supports_vision override was ignored")
	}
	unknown := DetectCapabilities(cfg, "totally-unknown-model-xyz", "https://x.example.com/v1")
	if unknown.MaxContextTokens != 0 {
		t.Fatalf("unknown max context tokens = %d, want 0", unknown.MaxContextTokens)
	}
}

func TestPortSessionCapabilityTrackerMarkFailedAndReset(t *testing.T) {
	tracker := agents.NewSessionCapabilityTracker()
	if !tracker.MarkFailed("tool_calling", 1) {
		t.Fatal("reaching max retries must disable the feature")
	}
	if tracker.IsAvailable("tool_calling", true) {
		t.Fatal("disabled feature reported available")
	}
	tracker.Reset("tool_calling")
	if !tracker.IsAvailable("tool_calling", true) {
		t.Fatal("reset feature still unavailable")
	}

	tracker = agents.NewSessionCapabilityTracker()
	if tracker.MarkFailed("thinking", 2) {
		t.Fatal("first failure must not disable before max retries")
	}
	if !tracker.IsAvailable("thinking", true) {
		t.Fatal("feature disabled before max retries")
	}
	if !tracker.MarkFailed("thinking", 2) {
		t.Fatal("second failure must reach max retries")
	}
}

func TestPortDefaultCapabilities(t *testing.T) {
	caps := agents.DefaultCapabilities()
	if !caps.FromDefaultFallback {
		t.Fatal("default capabilities must be flagged as fallback")
	}
	if caps.MaxContextTokens != 0 {
		t.Fatalf("default max context tokens = %d, want 0", caps.MaxContextTokens)
	}
	if caps.ThinkingEffort != "medium" {
		t.Fatalf("default thinking effort = %q, want medium", caps.ThinkingEffort)
	}
	if !caps.SupportsSystemRole {
		t.Fatal("default capabilities must support the system role")
	}
}

func TestPortLLMClientRequiresBothProviderHalves(t *testing.T) {
	client := func(apiKey, baseURL string) *LLMClient {
		return NewLLMClient(portCapabilityConfig(t, map[string]any{
			"llm_model_id": "qwen", "llm_api_key": apiKey, "llm_base_url": baseURL,
		}))
	}
	if !client("sk-test", "http://127.0.0.1:11434/v1").IsConfigured() {
		t.Fatal("configured client reported unconfigured")
	}
	if client("", "http://127.0.0.1:11434/v1").IsConfigured() {
		t.Fatal("client without api key reported configured")
	}
	if client("sk-test", "").IsConfigured() {
		t.Fatal("client without base url reported configured")
	}
}

func TestPortCapabilityEvidenceDiscovery(t *testing.T) {
	home := t.TempDir()
	discovery := capabilities.NewDiscoveryAt(home, "model", "https://example.test/v1/", "key", map[string]any{})
	if snapshot := discovery.Snapshot(); snapshot.Status != "unknown" {
		t.Fatalf("initial snapshot = %+v", snapshot)
	}
	if err := discovery.Record("tool_calling", true); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := discovery.Record("json_mode", false); err != nil {
		t.Fatalf("record json: %v", err)
	}
	if snapshot := discovery.Snapshot(); snapshot.Status != "ready" ||
		!snapshot.Result["tool_calling"] || snapshot.Result["json_mode"] {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	reloaded := capabilities.NewDiscoveryAt(home, "model", "https://example.test/v1", "key", map[string]any{})
	loaded := reloaded.Snapshot()
	if !loaded.Result["tool_calling"] {
		t.Fatalf("cache not reloaded: %+v", loaded)
	}
	calls := 0
	loaded = reloaded.Ensure(t.Context(), func(context.Context) capabilities.Evidence {
		calls++
		return capabilities.Evidence{Values: map[string]bool{"tool_calling": false}}
	}, false)
	if calls != 0 || !loaded.Result["tool_calling"] {
		t.Fatalf("cached ensure probed: calls=%d snapshot=%+v", calls, loaded)
	}
	reloaded.Ensure(t.Context(), func(context.Context) capabilities.Evidence {
		calls++
		return capabilities.Evidence{Values: map[string]bool{"json_mode": true}}
	}, true)
	if calls != 1 {
		t.Fatalf("force calls = %d", calls)
	}
	if snapshot := reloaded.Snapshot(); !snapshot.Result["json_mode"] || !snapshot.Result["tool_calling"] {
		t.Fatalf("merged snapshot = %+v", snapshot)
	}
	failure := capabilities.NewDiscoveryAt(home, "other", "https://example.test/v1", "key", nil)
	failed := failure.Ensure(t.Context(), func(context.Context) capabilities.Evidence {
		return capabilities.Evidence{TransientFailure: true}
	}, false)
	if failed.Status != "failed" || failed.RetryAfter == 0 {
		t.Fatalf("failure snapshot = %+v", failed)
	}
	if rejected := capabilities.UnsupportedCapability(errors.New("HTTP 400: unsupported parameter parallel_tool_calls")); rejected != "parallel_tool_calls" {
		t.Fatalf("unsupported = %q", rejected)
	}
}

func TestPortCapabilityRuntimeEnableDisable(t *testing.T) {
	home := t.TempDir()
	configPath := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(configPath, []byte("capabilities:\n  states: {}\n"), 0o644); err != nil {
		t.Fatalf("config: %v", err)
	}
	runtime := capabilities.NewRuntime(home, map[string]any{})
	reloads, unloads := 0, 0
	runtime.Hooks = capabilities.RuntimeHooks{
		ReloadTools:  func() error { reloads++; return nil },
		UnloadTools:  func() error { unloads++; return nil },
		ReloadSkills: func() error { reloads++; return nil },
	}
	results := runtime.Enable("tools", "")
	if results["tools"] != "reloaded" || reloads != 1 {
		t.Fatalf("enable results=%v reloads=%d", results, reloads)
	}
	if state := runtime.Snapshot()["states"].(map[string]capabilities.State)["tools"]; state.Generation != 1 || state.LoadedGeneration != 1 {
		t.Fatalf("state = %+v", state)
	}
	results = runtime.Disable("tools", "")
	if results["tools"] != "unloaded" || unloads != 1 {
		t.Fatalf("disable results=%v unloads=%d", results, unloads)
	}
	if state := runtime.Snapshot()["states"].(map[string]capabilities.State)["tools"]; state.Enabled || state.LoadedGeneration != -1 {
		t.Fatalf("disabled state = %+v", state)
	}
	runtime.Disable("skills", "review/code_review")
	if runtime.Snapshot()["skills"].(map[string]bool)["review/code_review"] {
		t.Fatal("named skill not disabled")
	}
	raw, err := config.LoadYAML(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	capabilitiesSection, _ := raw["capabilities"].(map[string]any)
	if capabilitiesSection["states"] == nil || capabilitiesSection["skills"] == nil {
		t.Fatalf("config not persisted: %v", capabilitiesSection)
	}
}
