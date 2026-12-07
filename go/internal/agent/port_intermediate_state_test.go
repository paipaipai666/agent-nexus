package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/agents"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
)

func TestPortIntermediateStateAccumulatesStepsAndToolOutputs(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{
			Text:             "I will read.",
			ReasoningContent: "Thinking about this...",
			ToolCalls: []domain.ToolCall{{
				ID: "port_call_a", Name: "file_read", Arguments: map[string]any{"path": "note.txt"},
			}},
			FinishReason: "tool_calls",
		},
		{Text: "Done", FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	result, err := instance.Run(context.Background(), "read note.txt")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(result.Steps) < 1 {
		t.Fatalf("steps = %d, want at least 1", len(result.Steps))
	}
	first := result.Steps[0]
	if len(first.ToolOutputs) != 1 {
		t.Fatalf("tool outputs = %+v, want 1", first.ToolOutputs)
	}
	if first.ToolOutputs[0]["tool"] != "file_read" {
		t.Fatalf("tool output name = %v", first.ToolOutputs[0])
	}
	if output, _ := first.ToolOutputs[0]["output"].(string); !strings.Contains(output, "content") {
		t.Fatalf("tool output = %q, want file content", output)
	}
	if first.ReasoningContent != "Thinking about this..." {
		t.Fatalf("reasoning content = %q", first.ReasoningContent)
	}
}

func TestPortIntermediateStateMultipleToolCallsAccumulate(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{
			Text: "I will read both.",
			ToolCalls: []domain.ToolCall{
				{ID: "port_multi_a", Name: "file_read", Arguments: map[string]any{"path": "note.txt"}},
				{ID: "port_multi_b", Name: "file_read", Arguments: map[string]any{"path": "extra.txt"}},
			},
			FinishReason: "tool_calls",
		},
		{Text: "Combined result", FinishReason: "stop"},
	}}
	instance, workspace, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	if err := os.WriteFile(filepath.Join(workspace, "extra.txt"), []byte("more content"), 0o644); err != nil {
		t.Fatalf("write extra: %v", err)
	}
	result, err := instance.Run(context.Background(), "read both")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(provider.requests))
	}
	if len(result.Steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(result.Steps))
	}
	if len(result.Steps[0].ToolCalls) != 2 {
		t.Fatalf("tool calls = %+v", result.Steps[0].ToolCalls)
	}
	if len(result.Steps[0].ToolOutputs) != 2 {
		t.Fatalf("tool outputs = %+v, want 2", result.Steps[0].ToolOutputs)
	}
}

func TestPortIntermediateStateEmitsToolPayloads(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{
			Text: "Reading.",
			ToolCalls: []domain.ToolCall{{
				ID: "port_event_call", Name: "file_read", Arguments: map[string]any{"path": "note.txt"},
			}},
			FinishReason: "tool_calls",
		},
		{Text: "Read it", FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	events := []agents.Event{}
	instance.OnEvent = func(event *agents.Event, _, _ *agents.State) {
		events = append(events, *event)
	}
	if _, err := instance.Run(context.Background(), "read note.txt"); err != nil {
		t.Fatalf("run: %v", err)
	}
	var started, done *agents.Event
	for index := range events {
		switch events[index].Type {
		case agents.EventToolStart:
			started = &events[index]
		case agents.EventToolDone:
			done = &events[index]
		}
	}
	if started == nil || done == nil {
		t.Fatalf("tool events = %+v", events)
	}
	if started.Payload["name"] != "file_read" || started.Payload["id"] != "port_event_call" {
		t.Fatalf("tool start payload = %+v", started.Payload)
	}
	if done.Payload["name"] != "file_read" || done.Payload["id"] != "port_event_call" {
		t.Fatalf("tool done payload = %+v", done.Payload)
	}
	if done.Payload["error"] != false {
		t.Fatalf("tool done error = %v", done.Payload["error"])
	}
	if result, _ := done.Payload["result"].(string); !strings.Contains(result, "content") {
		t.Fatalf("tool done result = %q", result)
	}
}
