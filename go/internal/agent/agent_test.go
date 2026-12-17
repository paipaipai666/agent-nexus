package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/memory"
	"agentnexus/internal/tools"
)

type scriptedProvider struct {
	results  []llm.StreamResult
	requests []llm.Request
}

func (p *scriptedProvider) StreamChat(_ context.Context, request llm.Request) (llm.StreamResult, error) {
	p.requests = append(p.requests, request)
	if len(p.results) == 0 {
		return llm.StreamResult{}, nil
	}
	result := p.results[0]
	p.results = p.results[1:]
	return result, nil
}

func buildAgent(t *testing.T, provider llm.Provider, overrides map[string]any) (*Agent, string, *scriptedProvider) {
	t.Helper()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "note.txt"), []byte("content\n"), 0o644); err != nil {
		t.Fatalf("write note: %v", err)
	}
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	data := map[string]any{
		"llm_model_id": "test-model",
		"llm_base_url": "https://example.invalid/v1",
		"llm_api_key":  "key",
	}
	for key, value := range overrides {
		data[key] = value
	}
	cfg, err := config.FromMap(data, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	client := NewLLMClient(cfg)
	client.Provider = provider
	client.MaxRetries = 1
	registry := tools.NewRegistry()
	toolkit := tools.NewToolkit(cfg, workspace)
	toolkit.NonInteractive = true
	if err := tools.RegisterCoreTools(registry, toolkit); err != nil {
		t.Fatalf("register: %v", err)
	}
	instance := New(cfg, client, registry, workspace)
	instance.MaxSteps = 10
	return instance, workspace, provider.(*scriptedProvider)
}

func TestProjectMemoryReusedWithinTurn(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{ToolCalls: []domain.ToolCall{{ID: "call_a", Name: "file_read", Arguments: map[string]any{"path": "note.txt"}}}, FinishReason: "tool_calls"},
		{Text: "done", FinishReason: "stop"}, {Text: "done again", FinishReason: "stop"},
	}}
	a, workspace, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	a.Memory = memory.NewManager(a.Config, "test", workspace, memory.NewShortTerm(100, 200000, ""), nil, nil)
	defer a.Memory.Close()
	a.ContextRecorder = func(step int, _ []domain.Message) {
		if step == 1 {
			if _, err := a.Memory.Project.AddEntry("decision", "updatedAfterFirstStep", ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, q := range []string{"read note.txt", "next turn"} {
		if _, err := a.Run(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if len(provider.requests) != 3 {
		t.Fatal(len(provider.requests))
	}
	for i, req := range provider.requests {
		seen := false
		for _, m := range req.Messages {
			if strings.Contains(domain.ContentText(m.Content), "updatedAfterFirstStep") {
				seen = true
			}
		}
		if seen != (i == 2) {
			t.Errorf("request %d saw new decision=%v", i, seen)
		}
	}
}

func TestAgentNativeToolRound(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: "I will read.", ToolCalls: []domain.ToolCall{{ID: "call_a", Name: "file_read", Arguments: map[string]any{"path": "note.txt"}}}, FinishReason: "tool_calls"},
		{Text: "The file says content.", FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})

	result, err := instance.Run(context.Background(), "read note.txt")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer == nil || *result.Answer != "The file says content." {
		t.Fatalf("answer %v steps %+v", result.Answer, result.Steps)
	}
	if len(result.Steps) != 2 {
		t.Fatalf("steps %d", len(result.Steps))
	}
	if len(result.Steps[0].ToolCalls) != 1 || result.Steps[0].ToolCalls[0].Name != "file_read" {
		t.Fatalf("step tool calls %+v", result.Steps[0].ToolCalls)
	}
	if len(result.Steps[0].ToolOutputs) != 1 {
		t.Fatalf("tool outputs %+v", result.Steps[0].ToolOutputs)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("requests %d", len(provider.requests))
	}
	if len(provider.requests[0].Tools) == 0 {
		t.Fatalf("native request had no tools")
	}
	second := provider.requests[1].Messages
	foundTool := false
	foundAssistant := false
	for _, message := range second {
		if message.Role == "tool" && strings.Contains(domain.ContentText(message.Content), "content") {
			foundTool = true
		}
		if message.Role == "assistant" && len(message.ToolCalls) == 1 {
			foundAssistant = true
		}
	}
	if !foundTool || !foundAssistant {
		t.Fatalf("second request missing tool exchange: %+v", second)
	}
}

func TestAgentTagsToolMemoryForCompaction(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: "I will read.", ToolCalls: []domain.ToolCall{{ID: "call_a", Name: "file_read", Arguments: map[string]any{"path": "note.txt"}}}, FinishReason: "tool_calls"},
		{Text: "done", FinishReason: "stop"},
	}}
	instance, workspace, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	instance.Memory = memory.NewManager(instance.Config, "test", workspace, memory.NewShortTerm(100, 200000, ""), nil, nil)
	defer instance.Memory.Close()
	if _, err := instance.Run(context.Background(), "read note.txt"); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, entry := range instance.Memory.ShortTerm.All() {
		if entry.Role == "tool" && strings.HasPrefix(entry.Content, "[file_read] ") {
			name, _ := memory.ParseToolMessage(entry.Content)
			if name != "file_read" || !memory.IsRecoverableTool(name) {
				t.Fatalf("tool memory not recoverable: %q", entry.Content)
			}
			if formatted := formatToolForContext(entry.Content, 2000); strings.Contains(formatted, "[file_read]") {
				t.Fatalf("history kept tool tag: %q", formatted)
			}
			return
		}
	}
	t.Fatal("tool memory was not tagged")
}

func TestAgentJSONProtocolRound(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: `{"thought": "look", "tool": "file_read", "params": {"path": "note.txt"}}`, FinishReason: "stop"},
		{Text: `{"answer": "done: content"}`, FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{
		"model_tool_calling": false,
		"model_json_mode":    false,
	})

	result, err := instance.Run(context.Background(), "read note.txt")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer == nil || *result.Answer != "done: content" {
		t.Fatalf("answer %v", result.Answer)
	}
	if len(result.Steps) != 2 {
		t.Fatalf("steps %d", len(result.Steps))
	}
	if len(provider.requests[0].Tools) != 0 {
		t.Fatalf("json request unexpectedly had tools")
	}
	lastMessage := provider.requests[0].Messages[len(provider.requests[0].Messages)-1]
	if !strings.Contains(domain.ContentText(lastMessage.Content), "== 输出格式") {
		t.Fatalf("json format section missing: %q", domain.ContentText(lastMessage.Content))
	}
}

func TestAgentRetriesEmptyResponse(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: "", FinishReason: "stop"},
		{Text: "recovered answer", FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	result, err := instance.Run(context.Background(), "question")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer == nil || *result.Answer != "recovered answer" {
		t.Fatalf("answer %v", result.Answer)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("requests %d", len(provider.requests))
	}
}

func TestAgentStopsAtMaxSteps(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: "use tool", ToolCalls: []domain.ToolCall{{ID: "c1", Name: "file_read", Arguments: map[string]any{"path": "note.txt"}}}, FinishReason: "tool_calls"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	instance.MaxSteps = 1
	result, err := instance.Run(context.Background(), "question")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer == nil || !strings.Contains(*result.Answer, "已达到最大步数") {
		t.Fatalf("answer %v", result.Answer)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("requests %d", len(provider.requests))
	}
}
