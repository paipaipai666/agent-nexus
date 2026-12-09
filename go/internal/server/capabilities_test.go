package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

func TestCapabilitiesEndpointReflectsConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg, err := config.FromMap(map[string]any{
		"llm_model_id": "cap-model", "llm_base_url": "https://cap.example/v1", "llm_api_key": "cap-key",
		"model_tool_calling": false, "model_json_mode": true,
	}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	httpServer := httptest.NewServer(New(runtime, "127.0.0.1", 0, "").Handler())
	defer httpServer.Close()

	payload := getJSON(t, httpServer.URL+"/api/config/llm/capabilities")
	if payload["tool_calling"] != false || payload["json_mode"] != true {
		t.Fatalf("capabilities do not reflect config: %v", payload)
	}
	if payload["source"] != "config" {
		t.Fatalf("source %v, want config", payload["source"])
	}
	if _, exists := payload["discovery_status"]; exists {
		t.Fatalf("discovery_status should be gone: %v", payload)
	}
	if _, exists := payload["session_disabled"]; !exists {
		t.Fatalf("session_disabled missing: %v", payload)
	}
	response, err := http.Post(httpServer.URL+"/api/config/llm/capabilities/refresh", "application/json", nil)
	if err != nil {
		t.Fatalf("post refresh: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("refresh endpoint status %d, want 404", response.StatusCode)
	}
}
