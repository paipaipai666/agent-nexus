package regression

import (
	"agentnexus/internal/prompts"
	"agentnexus/internal/rag"
	"fmt"
	"testing"

	"agentnexus/internal/agent"
	"agentnexus/internal/agents"
	"agentnexus/internal/cli"
	"agentnexus/internal/config"
	"agentnexus/internal/llm"
	"agentnexus/internal/memory"
	"agentnexus/internal/tools"
)

func TestConfigDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	cfg, err := config.FromMap(map[string]any{}, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.LLMModelID != "" || cfg.LLMBaseURL != "" {
		t.Fatalf("expected empty defaults, got model=%q base=%q", cfg.LLMModelID, cfg.LLMBaseURL)
	}
	if cfg.MaxAgentSteps == 0 {
		t.Fatalf("default max agent steps not set")
	}
}

func TestShortTermMemoryAndTokenEstimation(t *testing.T) {
	stm := memory.NewShortTerm(50, 0, "")
	stm.Append("user", "Hello world", nil)
	stm.Append("assistant", "Hi there, how can I help?", nil)
	if len(stm.All()) != 2 {
		t.Fatalf("entries = %d", len(stm.All()))
	}
	tokens := stm.EstimateTokens()
	if tokens <= 0 || tokens >= 100 {
		t.Fatalf("estimated tokens = %d", tokens)
	}

	chinese := memory.NewShortTerm(50, 0, "")
	chinese.Append("user", "你好世界，这是一个测试消息", nil)
	if chinese.EstimateTokens() <= 0 {
		t.Fatal("chinese token estimation should be positive")
	}

	empty := memory.NewShortTerm(50, 0, "")
	if empty.EstimateTokens() != 0 {
		t.Fatalf("empty estimate = %d", empty.EstimateTokens())
	}
	if memory.CountTokens("") != 0 {
		t.Fatal("empty text should have zero tokens")
	}
}

func TestLongTermMemoryPersistence(t *testing.T) {
	mock := newMockLLM(t, nil)
	runtime, _ := newRuntime(t, mock, nil)
	longTerm, err := runtime.LongTermMemory()
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	if _, err := longTerm.SaveText("session-1", "用户喜欢简洁回答", "user_preference", 0.9, nil); err != nil {
		t.Fatalf("save: %v", err)
	}
	recent, err := longTerm.ListRecent(3)
	if err != nil || len(recent) == 0 {
		t.Fatalf("recent: %v %+v", err, recent)
	}
}

func TestToolRegistryRegisterAndInvoke(t *testing.T) {
	registry := tools.NewRegistry()
	err := registry.Register(tools.ToolMeta{
		Name:        "Echo",
		Description: "回显",
		ParamSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"x": map[string]any{"type": "string"}},
		},
		Enabled: true,
	}, func(params map[string]any) (any, error) {
		return "ECHO:" + fmt.Sprint(params["x"]), nil
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	result, err := registry.Invoke("Echo", map[string]any{"x": "hello"}, "")
	if err != nil || result != "ECHO:hello" {
		t.Fatalf("invoke: %v %v", result, err)
	}
	if _, err := registry.Invoke("Missing", nil, ""); err == nil {
		t.Fatal("expected missing tool error")
	}
}

func TestCapabilitiesAndTracker(t *testing.T) {
	cfg := newTestConfig(t, "https://api.openai.com/v1", nil)
	caps := agent.DetectCapabilities(cfg, "unknown/model", "https://example.com")
	if caps.SupportsToolCalling || !caps.FromDefaultFallback {
		t.Fatalf("unexpected defaults: %+v", caps)
	}

	enabled := newTestConfig(t, "https://api.openai.com/v1", map[string]any{"model_tool_calling": true})
	capsEnabled := agent.DetectCapabilities(enabled, "unknown/model", "https://example.com")
	if !capsEnabled.SupportsToolCalling || capsEnabled.FromDefaultFallback {
		t.Fatalf("configured capability not applied: %+v", capsEnabled)
	}

	tracker := agents.NewSessionCapabilityTracker()
	if !tracker.IsAvailable("tool_calling", true) {
		t.Fatal("tool_calling should start available")
	}
	tracker.MarkFailed("tool_calling", 1)
	if tracker.IsAvailable("tool_calling", true) {
		t.Fatal("tool_calling should be disabled after failure")
	}
	if !tracker.IsAvailable("json_mode", true) {
		t.Fatal("unrelated capability should remain available")
	}
	tracker.Reset("tool_calling")
	if !tracker.IsAvailable("tool_calling", true) {
		t.Fatal("reset should re-enable tool_calling")
	}
}

func TestStreamResultTruncation(t *testing.T) {
	if (llm.StreamResult{FinishReason: "stop"}).Truncated() {
		t.Fatal("stop should not be truncated")
	}
	for _, reason := range []string{"length", "max_tokens"} {
		if !(llm.StreamResult{FinishReason: reason}).Truncated() {
			t.Fatalf("%s should be truncated", reason)
		}
	}
}

func TestCLIEntry(t *testing.T) {
	if cli.NewRootCommand() == nil {
		t.Fatal("root command is nil")
	}
}

func TestEvalPromptTemplates(t *testing.T) {
	for _, name := range []string{"eval_faithfulness", "eval_correctness", "eval_citation", "eval_generate"} {
		if text := prompts.LoadEvalPrompt(name); len(text) == 0 {
			t.Fatalf("missing eval prompt %s", name)
		}
	}
	if names := prompts.EvalPromptNames(); len(names) < 8 {
		t.Fatalf("eval prompts = %v", names)
	}
	if prompts.LoadEvalPrompt("missing") != "" {
		t.Fatal("missing prompt should be empty")
	}
}

func TestCleanTextRegression(t *testing.T) {
	if cleaned := rag.CleanText("hello\r\n\r\n\r\nworld"); cleaned != "hello\n\nworld" {
		t.Fatalf("cleaned = %q", cleaned)
	}
}
