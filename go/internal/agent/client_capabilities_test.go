package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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

func TestResolveCapabilitiesIgnoresVersionOneCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	disabled := false
	cfg := config.Default()
	cfg.ModelToolCalling = &disabled
	model, baseURL, apiKey := "legacy-model", "https://legacy.example", "legacy-key"
	discovery := capabilities.NewDiscoveryAt(home, model, baseURL, apiKey, nil)
	legacy := map[string]any{
		"version":    1,
		"expires_at": float64(time.Now().Add(time.Hour).Unix()),
		"result":     map[string]any{"tool_calling": true, "json_mode": true, "thinking": true},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(discovery.Path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(discovery.Path, raw, 0o644); err != nil {
		t.Fatalf("write version one cache: %v", err)
	}
	caps := ResolveCapabilities(&cfg, model, baseURL, apiKey)
	if caps.SupportsToolCalling {
		t.Fatalf("version one cache overrode model_tool_calling=false: %+v", caps)
	}
	if after, err := os.ReadFile(discovery.Path); err != nil || string(after) != string(raw) {
		t.Fatalf("resolution rewrote the cache file: %s", string(after))
	}
}

func TestResolveCapabilitiesDoesNotWriteCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg := config.Default()
	model, baseURL, apiKey := "no-write-model", "https://no-write.example", "no-write-key"
	ResolveCapabilities(&cfg, model, baseURL, apiKey)
	if _, err := os.Stat(filepath.Join(home, "capability-cache")); err == nil {
		t.Fatal("capability resolution created a cache directory")
	}
}
