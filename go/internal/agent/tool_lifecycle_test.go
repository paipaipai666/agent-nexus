package agent

import (
	"context"
	"strings"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/react"
	"agentnexus/internal/tools"
)

func TestAgentStopsDeniedAndCancelledCallsAtApproval(t *testing.T) {
	for _, decision := range []string{"no_channel", "user_denied", "cancelled", "user_allowed"} {
		t.Run(decision, func(t *testing.T) {
			registry := tools.NewRegistry()
			run, cancel := context.WithCancel(t.Context())
			defer cancel()
			if decision != "no_channel" {
				registry.SetApprover(func(string) bool {
					if decision == "cancelled" {
						cancel()
					}
					return decision != "user_denied"
				})
			}
			ran := false
			meta := tools.ToolMeta{Name: "guarded", Enabled: true, RequireHITL: true, AuditEnabled: true, RiskLevel: tools.RiskHigh}
			if err := registry.Register(meta, func(map[string]any) (any, error) {
				ran = true
				return "[blocked] ordinary tool output", nil
			}); err != nil {
				t.Fatal(err)
			}
			f := newToolFixture(t, registry)
			f.agent.runContext = run
			f.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "test", Name: meta.Name}}
			f.run()
			done := f.eventPayload(react.EventToolDone)
			allowed := decision == "user_allowed"
			if ran != allowed || done["error"] != !allowed || done["risk_level"] != "high" {
				t.Fatalf("ran=%v, result=%+v", ran, done)
			}
			if len(f.ctx.Steps[0].ToolOutputs) != 1 || len(registry.AuditLog()) != 1 {
				t.Fatalf("step=%+v audit=%+v", f.ctx.Steps[0], registry.AuditLog())
			}
		})
	}
}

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
