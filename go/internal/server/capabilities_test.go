package server

import (
	"net/http/httptest"
	"testing"

	"agentnexus/internal/agent"
	"agentnexus/internal/app"
	"agentnexus/internal/capabilities"
	"agentnexus/internal/config"
)

func TestCapabilitiesEndpointUsesSameResolutionAsClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "cap-model", "llm_base_url": "https://cap.example/v1", "llm_api_key": "cap-key",
		"model_tool_calling": false,
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	model, baseURL, apiKey, _ := cfg.ActiveProfile()
	if err := capabilities.NewDiscoveryAt(home, model, baseURL, apiKey, nil).Record("tool_calling", true); err != nil {
		t.Fatalf("record evidence: %v", err)
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	httpServer := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	defer httpServer.Close()

	payload := getJSON(t, httpServer.URL+"/api/config/llm/capabilities")
	resolved := agent.ResolveCapabilities(cfg, model, baseURL, apiKey)
	if payload["tool_calling"] != resolved.SupportsToolCalling {
		t.Fatalf("tool_calling %v, resolved %v", payload["tool_calling"], resolved.SupportsToolCalling)
	}
	if payload["tool_calling"] != true {
		t.Fatalf("probe evidence not reflected in endpoint: %v", payload)
	}
	if payload["json_mode"] != resolved.SupportsJSONMode {
		t.Fatalf("json_mode %v, resolved %v", payload["json_mode"], resolved.SupportsJSONMode)
	}
}
