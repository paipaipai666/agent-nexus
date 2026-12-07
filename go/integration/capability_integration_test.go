package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"agentnexus/internal/agent"
	"agentnexus/internal/config"
	"agentnexus/internal/server"
)

func integrationCaptureCount(capture *captureServer) int {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	return len(capture.bodies)
}

func TestIntegrationCapabilityReadIsLocal(t *testing.T) {
	runtime, _, _, llm := newRuntime(t)
	httpServer := httptest.NewServer(server.New(runtime, "127.0.0.1", 0, "").Handler())
	t.Cleanup(httpServer.Close)

	status, body, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/config/llm/capabilities", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("capabilities: status = %d err = %v body = %v", status, err, body)
	}
	if integrationString(body["source"]) != "unknown" {
		t.Fatalf("source = %v", body["source"])
	}
	if integrationString(body["discovery_status"]) != "unknown" {
		t.Fatalf("discovery_status = %v", body["discovery_status"])
	}
	status, body, err = integrationJSONRequest(http.MethodPost,
		httpServer.URL+"/api/config/llm/capabilities/refresh", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("refresh capabilities: status = %d err = %v body = %v", status, err, body)
	}
	if count := integrationCaptureCount(llm); count != 0 {
		t.Fatalf("capability read contacted the model %d times", count)
	}
}

func TestIntegrationCapabilityReadUsesSessionSnapshot(t *testing.T) {
	runtime, workspace, _, _ := newRuntime(t)
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	session.Agent.Client.Caps.SupportsToolCalling = true
	session.Agent.Client.Caps.SupportsVision = true
	session.Agent.Client.Caps.FromDefaultFallback = false

	httpServer := httptest.NewServer(server.New(runtime, "127.0.0.1", 0, "").Handler())
	t.Cleanup(httpServer.Close)
	status, body, err := integrationJSONRequest(http.MethodGet,
		httpServer.URL+"/api/config/llm/capabilities", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("capabilities: status = %d err = %v body = %v", status, err, body)
	}
	if integrationString(body["source"]) != "config" {
		t.Fatalf("source = %v", body["source"])
	}
	if body["tool_calling"] != true || body["vision"] != true {
		t.Fatalf("capabilities = %v", body)
	}
}

func TestIntegrationCapabilityOverridesAndModelSwitch(t *testing.T) {
	baseURL := "http://127.0.0.1:1/v1"
	home := t.TempDir()
	cfg, err := config.FromMap(map[string]any{
		"active_model": "fixture/model-a",
		"llm_providers": []any{map[string]any{
			"name": "fixture", "base_url": baseURL, "api_key": "key", "timeout": 5,
			"models": []any{
				map[string]any{"model_id": "model-a", "override": map[string]any{
					"supports_tool_calling":        true,
					"supports_parallel_tool_calls": true,
					"supports_vision":              true,
					"supports_json_mode":           true,
					"context_length":               123456,
					"max_output_tokens":            4096,
				}},
				map[string]any{"model_id": "model-b", "override": map[string]any{
					"supports_tool_calling": false,
				}},
			},
		}},
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	model, resolvedURL, _, _ := cfg.ActiveProfile()
	if model != "model-a" || resolvedURL != baseURL {
		t.Fatalf("active profile = %q %q", model, resolvedURL)
	}

	capsA := agent.DetectCapabilities(cfg, model, resolvedURL)
	if !capsA.SupportsToolCalling || !capsA.SupportsParallelToolCalls || !capsA.SupportsVision || !capsA.SupportsJSONMode {
		t.Fatalf("capsA = %+v", capsA)
	}
	if capsA.MaxContextTokens != 123456 || capsA.MaxOutputTokens != 4096 {
		t.Fatalf("capsA limits = %+v", capsA)
	}
	if capsA.FromDefaultFallback {
		t.Fatalf("explicit overrides should not be reported as fallback: %+v", capsA)
	}
	if _, unknown := capsA.UnknownFeatures["tool_calling"]; unknown {
		t.Fatalf("tool_calling should be known: %+v", capsA.UnknownFeatures)
	}

	capsB := agent.DetectCapabilities(cfg, "model-b", resolvedURL)
	if capsB.SupportsToolCalling {
		t.Fatalf("model-b inherited model-a capabilities: %+v", capsB)
	}
	if _, unknown := capsB.UnknownFeatures["tool_calling"]; unknown {
		t.Fatalf("model-b tool_calling should be configured: %+v", capsB.UnknownFeatures)
	}

	capsAAgain := agent.DetectCapabilities(cfg, "model-a", resolvedURL)
	if !capsAAgain.SupportsToolCalling {
		t.Fatalf("model-a snapshot was not rebuilt: %+v", capsAAgain)
	}
}

func TestIntegrationCapabilityDefaultsAreUnknownWithoutProbe(t *testing.T) {
	home := t.TempDir()
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "plain-model", "llm_base_url": "http://127.0.0.1:1/v1", "llm_api_key": "key",
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	caps := agent.DetectCapabilities(cfg, "plain-model", "http://127.0.0.1:1/v1")
	if !caps.FromDefaultFallback {
		t.Fatalf("expected fallback capabilities: %+v", caps)
	}
	for _, feature := range []string{"tool_calling", "json_mode", "parallel_tool_calls"} {
		if _, unknown := caps.UnknownFeatures[feature]; !unknown {
			t.Fatalf("%s should be unknown: %+v", feature, caps.UnknownFeatures)
		}
	}
	if !caps.SupportsSystemRole {
		t.Fatalf("system role default lost: %+v", caps)
	}
}
