package agent

import (
	"reflect"
	"testing"

	"agentnexus/internal/capabilities"
	"agentnexus/internal/config"
)

func TestResolveCapabilitiesMatchesClient(t *testing.T) {
	cfg := config.Default()
	cfg.LLMModelID = "test-model"
	cfg.LLMBaseURL = "https://example.invalid"
	cfg.LLMAPIKey = "test-key"
	t.Setenv("AGENTNEXUS_HOME", t.TempDir())
	client := NewLLMClient(&cfg)
	model, baseURL, apiKey, _ := cfg.ActiveProfile()
	resolved := ResolveCapabilities(&cfg, model, baseURL, apiKey)
	if !reflect.DeepEqual(client.Caps, resolved) {
		t.Fatalf("client caps %+v != resolved caps %+v", client.Caps, resolved)
	}
}

func TestResolveCapabilitiesAppliesProbeEvidence(t *testing.T) {
	cfg := config.Default()
	model, baseURL, apiKey := "evidence-model", "https://evidence.example", "evidence-key"
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	discovery := capabilities.NewDiscoveryAt(home, model, baseURL, apiKey, nil)
	if err := discovery.Record("tool_calling", false); err != nil {
		t.Fatalf("record evidence: %v", err)
	}
	resolved := ResolveCapabilities(&cfg, model, baseURL, apiKey)
	if resolved.SupportsToolCalling {
		t.Fatalf("probe evidence was ignored: %+v", resolved)
	}
}
