package agent

import (
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/react"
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
	tracker := react.NewSessionCapabilityTracker()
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

	tracker = react.NewSessionCapabilityTracker()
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
	caps := react.DefaultCapabilities()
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

func TestPortLLMClientReadinessMatchesProviderAuthentication(t *testing.T) {
	client := func(apiKey, baseURL string) *LLMClient {
		return NewLLMClient(portCapabilityConfig(t, map[string]any{
			"llm_model_id": "qwen", "llm_api_key": apiKey, "llm_base_url": baseURL,
		}))
	}
	if !client("sk-test", "http://127.0.0.1:11434/v1").IsConfigured() {
		t.Fatal("configured client reported unconfigured")
	}
	if !client("", "http://127.0.0.1:11434/v1").IsConfigured() {
		t.Fatal("anonymous compatible model reported unconfigured")
	}
	if client("", "https://api.anthropic.com/v1").IsConfigured() {
		t.Fatal("Anthropic client without api key reported configured")
	}
	if client("sk-test", "").IsConfigured() {
		t.Fatal("client without base url reported configured")
	}
}
