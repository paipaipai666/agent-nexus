package agent

import (
	"strings"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/tools"
)

func TestJSONToolRoundRecordsCallsAndOutputs(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: `{"type":"tool_call","tool":"file_read","params":{"path":"note.txt"}}`, FinishReason: "stop"},
		{Text: `{"type":"answer","text":"done"}`, FinishReason: "stop"},
	}}
	a, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": false, "model_json_mode": true})
	result, err := a.Run(t.Context(), "read")
	if err != nil {
		t.Fatal(err)
	}
	step := result.Steps[0]
	if len(step.ToolCalls) != 1 || step.ToolCalls[0].ID == "" || len(step.ToolOutputs) != 1 || step.ToolOutputs[0]["tool"] != "file_read" {
		t.Fatalf("incomplete tool step: %+v", step)
	}
}

func TestIncompleteBatchRetainsFailedCallsWithoutExecuting(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{
		{FinishReason: "length", ToolCalls: []domain.ToolCall{
			{Name: "probe", ID: "call_1_1"}, {Name: "probe", ID: "call_1_1"}, {Name: "probe"},
		}},
		{FinishReason: "stop", Text: "recovered"},
	}}
	a, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	invocations := 0
	if err := a.Registry.Register(tools.ToolMeta{Name: "probe", Enabled: true}, func(map[string]any) (any, error) {
		invocations++
		return "unexpected", nil
	}); err != nil {
		t.Fatal(err)
	}
	result, err := a.Run(t.Context(), "read")
	if err != nil || invocations != 0 || len(provider.requests) != 2 {
		t.Fatalf("run: %v, invoked %d, requests %d", err, invocations, len(provider.requests))
	}
	step := result.Steps[0]
	if len(step.ToolCalls) != 3 || len(step.ToolOutputs) != 3 {
		t.Fatalf("truncated calls lost: %+v", step)
	}
	ids := map[string]bool{}
	for _, message := range provider.requests[1].Messages {
		if message.Role == "tool" && strings.Contains(domain.ContentText(message.Content), "未执行") {
			ids[message.ToolCallID] = true
		}
	}
	if len(ids) != 3 || ids[""] || !ids["call_1_1"] {
		t.Fatalf("expected three distinct tool responses: %v", ids)
	}
	for _, call := range step.ToolCalls {
		if !ids[call.ID] {
			t.Fatalf("missing tool response for %q", call.ID)
		}
	}
}
