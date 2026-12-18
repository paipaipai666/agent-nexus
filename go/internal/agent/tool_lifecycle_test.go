package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/react"
	"agentnexus/internal/tools"
	"agentnexus/internal/trace"
)

func TestCancelBetweenToolsClosesTraceAndReportsRemainingCalls(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{{FinishReason: "tool_calls", ToolCalls: []domain.ToolCall{
		{Name: "probe", ID: "one"}, {Name: "probe", ID: "two"},
	}, Usage: domain.Usage{InputTokens: 83, OutputTokens: 12}}}}
	a, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	run, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	if err := a.Registry.Register(tools.ToolMeta{Name: "probe", Enabled: true}, func(map[string]any) (any, error) {
		calls++
		cancel()
		return "completed", nil
	}); err != nil {
		t.Fatal(err)
	}
	var root *trace.Span
	var results []map[string]any
	a.OnEvent = func(event *react.Event, _, _ *react.State) {
		if event.Type == react.EventToolDone {
			root = a.TraceContext.Spans[0]
			results = append(results, event.Payload)
		}
	}
	_, err := a.Run(run, "cancel")
	if !errors.Is(err, react.ErrCancelled) || calls != 1 || len(results) != 2 || results[0]["result"] != "completed" || results[1]["error"] != true {
		t.Fatalf("err=%v calls=%d results=%v", err, calls, results)
	}
	if root == nil || a.StepCount != 1 || a.TotalUsage.InputTokens != 83 || a.TotalUsage.OutputTokens != 12 || root.Metadata["steps"] != 1 {
		t.Fatalf("cancelled run lost completed step usage: %d %+v %+v", a.StepCount, a.TotalUsage, root)
	}
	if a.TraceContext != nil || root == nil || root.EndTime == 0 || root.Metadata["status"] != "cancelled" {
		t.Fatalf("trace still active or missing cancellation: %+v", root)
	}
}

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

func TestSkippedCallsKeepRiskAndStepResults(t *testing.T) {
	for _, reason := range []string{"PLAN_MODE_BLOCKED", "CANCELLED"} {
		t.Run(reason, func(t *testing.T) {
			registry := tools.NewRegistry()
			if err := registry.Register(tools.ToolMeta{Name: "write", Enabled: true, RiskLevel: tools.RiskHigh}, func(map[string]any) (any, error) {
				t.Error("unexpected execution")
				return nil, nil
			}); err != nil {
				t.Fatal(err)
			}
			f := newToolFixture(t, registry)
			f.agent.PlanMode = func() bool { return true }
			f.ctx.Run.CancelChecker = func() bool { return reason == "CANCELLED" }
			f.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "a", Name: "write"}, {ID: "b", Name: "write"}}
			f.run()
			if len(f.events) != 4 || len(f.ctx.Messages) != 2 || len(f.ctx.Steps[0].ToolOutputs) != 2 {
				t.Fatalf("events=%d messages=%d outputs=%v", len(f.events), len(f.ctx.Messages), f.ctx.Steps[0].ToolOutputs)
			}
			for i, id := range []string{"a", "b"} {
				start, done := f.events[i], f.events[i+2]
				if start.Type != react.EventToolStart || done.Type != react.EventToolDone || start.Payload["id"] != id || done.Payload["id"] != id || done.Payload["risk_level"] != "high" || done.Payload["error"] != true {
					t.Fatalf("events: %+v %+v", start, done)
				}
				message := f.ctx.Messages[i]
				if message.ToolCallID != id || !strings.Contains(domain.ContentText(message.Content), reason) || message.Content != f.ctx.Steps[0].ToolOutputs[i]["output"] {
					t.Fatalf("wrong observation: %+v", message)
				}
			}
		})
	}
}

func TestFailedTodoUpdateCannotFinishFromOldState(t *testing.T) {
	f := newToolFixture(t, tools.NewRegistry())
	f.agent.Todo = &tools.TodoList{Items: []tools.TodoItem{{ID: 1, Status: "done"}}}
	f.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "missing", Name: "todo_update"}}
	events := f.agent.onToolsRequested(f.ctx, &react.Event{Payload: map[string]any{"text": "premature"}})
	if len(events) != 1 || events[0].Type != react.EventToolsDone || f.ctx.LastAnswer != nil {
		t.Fatalf("failed update ended the turn: %+v", events)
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
