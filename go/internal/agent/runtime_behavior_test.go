package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"agentnexus/internal/agents"
	"agentnexus/internal/domain"
	"agentnexus/internal/jsonx"
	"agentnexus/internal/llm"
	"agentnexus/internal/tools"
)

func TestAgentRoundRecordsStepReasoningAndUsage(t *testing.T) {
	provider := &scriptedProvider{results: []llm.StreamResult{{
		Text:             "the answer",
		ReasoningContent: "reasoning_text",
		Usage:            domain.Usage{InputTokens: 100, OutputTokens: 200},
		FinishReason:     "stop",
	}}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	result, err := instance.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Answer == nil || *result.Answer != "the answer" {
		t.Fatalf("answer = %v", result.Answer)
	}
	if len(result.Steps) != 1 {
		t.Fatalf("steps = %d, want 1", len(result.Steps))
	}
	if result.Steps[0].Content != "the answer" {
		t.Fatalf("step content = %q", result.Steps[0].Content)
	}
	if result.Steps[0].ReasoningContent != "reasoning_text" {
		t.Fatalf("step reasoning = %q", result.Steps[0].ReasoningContent)
	}
	if instance.TotalUsage.InputTokens != 100 || instance.TotalUsage.OutputTokens != 200 {
		t.Fatalf("total usage = %+v", instance.TotalUsage)
	}
}

func TestAgentCancelReturnsTypedError(t *testing.T) {
	instance, _, _ := buildAgent(t, &scriptedProvider{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := instance.Run(ctx, "question")
	if !errors.Is(err, agents.ErrCancelled) {
		t.Fatalf("error = %v, want ErrCancelled", err)
	}
}

func TestFailTruncatedToolCallsFailsBatchWithoutExecuting(t *testing.T) {
	instance := &Agent{Output: func(string) {}}
	ctx := agents.NewContext()
	ctx.Run.CurrentStep = 1
	ctx.LastResponseText = "Let me read the file"
	ctx.Steps = []agents.AgentStep{{StepID: 1}}
	ctx.Tool.PendingToolCalls = []domain.ToolCall{{
		ID: "c1", Name: "read", Arguments: map[string]any{"path": "f.py"},
	}}

	events := instance.failTruncatedToolCalls(ctx)

	if len(events) != 1 || events[0].Type != agents.EventRoundReady {
		t.Fatalf("events = %+v, want ROUND_READY", events)
	}
	if len(ctx.Tool.PendingToolCalls) != 0 {
		t.Fatalf("pending calls not cleared: %+v", ctx.Tool.PendingToolCalls)
	}
	toolMessages := 0
	for _, message := range ctx.Messages {
		if message.Role != "tool" {
			continue
		}
		toolMessages++
		if message.ToolCallID != "c1" {
			t.Fatalf("tool_call_id = %q", message.ToolCallID)
		}
		if !strings.Contains(domain.ContentText(message.Content), "未执行") {
			t.Fatalf("tool message = %q", domain.ContentText(message.Content))
		}
	}
	if toolMessages != 1 {
		t.Fatalf("tool messages = %d, want 1", toolMessages)
	}
	assistantWithCalls := false
	for _, message := range ctx.Messages {
		if message.Role == "assistant" && len(message.ToolCalls) > 0 {
			assistantWithCalls = true
		}
	}
	if !assistantWithCalls {
		t.Fatalf("assistant message did not carry failed tool calls: %+v", ctx.Messages)
	}
}

func newRecoverAgent() *Agent {
	return &Agent{Client: &LLMClient{}, Output: func(string) {}}
}

func newRecoverContext(strategy agents.CallingStrategy, retries int) *agents.Context {
	ctx := agents.NewContext()
	ctx.Run.Strategy = strategy
	ctx.Run.JSONRetries = retries
	ctx.Memory.SessionCaps = agents.NewSessionCapabilityTracker()
	return ctx
}

func TestOnRecoverFatalFaultAborts(t *testing.T) {
	instance := newRecoverAgent()
	events := instance.onRecover(agents.NewContext(), &agents.Event{
		Type:    agents.EventFault,
		Payload: map[string]any{"fatal": true, "detail": "boom"},
	})
	if len(events) != 1 || events[0].Type != agents.EventAbort {
		t.Fatalf("events = %+v, want ABORT", events)
	}
}

func TestOnRecoverNoToolsNoTextRetriesWithoutDegrading(t *testing.T) {
	instance := newRecoverAgent()
	ctx := newRecoverContext(agents.StrategyNativeTools, 0)

	events := instance.onRecover(ctx, &agents.Event{
		Type:    agents.EventFault,
		Payload: map[string]any{"no_tools_no_text": true},
	})

	if len(events) != 1 || events[0].Type != agents.EventRoundReady {
		t.Fatalf("events = %+v, want ROUND_READY", events)
	}
	if ctx.Run.JSONRetries != 1 {
		t.Fatalf("json retries = %d, want 1", ctx.Run.JSONRetries)
	}
	if _, disabled := ctx.Memory.SessionCaps.DisabledFeatures["tool_calling"]; disabled {
		t.Fatalf("tool_calling was disabled")
	}
}

func TestOnRecoverEmptyResponseWithBudgetRetries(t *testing.T) {
	instance := newRecoverAgent()
	ctx := newRecoverContext(agents.StrategyJSONMode, 0)

	events := instance.onRecover(ctx, &agents.Event{
		Type:    agents.EventFault,
		Payload: map[string]any{"reason": agents.RetryEmptyResponse, "detail": ""},
	})

	if len(events) != 1 || events[0].Type != agents.EventRoundReady {
		t.Fatalf("events = %+v, want ROUND_READY", events)
	}
	if ctx.Run.JSONRetries != 1 {
		t.Fatalf("json retries = %d, want 1", ctx.Run.JSONRetries)
	}
}

func TestOnRecoverParseErrorExhaustedSalvagesWithoutDegrading(t *testing.T) {
	cases := []struct {
		name     string
		strategy agents.CallingStrategy
		text     string
		disabled string
	}{
		{"json mode", agents.StrategyJSONMode, "not json", "json_mode"},
		{"prompt json", agents.StrategyPromptJSON, "最终答案是 42，虽然格式不对", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			instance := newRecoverAgent()
			ctx := newRecoverContext(tc.strategy, 2)
			ctx.LastResponseText = tc.text

			events := instance.onRecover(ctx, &agents.Event{
				Type:    agents.EventFault,
				Payload: map[string]any{"reason": agents.RetryParseError, "detail": "broken"},
			})

			if len(events) != 1 || events[0].Type != agents.EventAnswerReady {
				t.Fatalf("events = %+v, want ANSWER_READY", events)
			}
			if ctx.LastAnswer == nil {
				t.Fatalf("answer is nil, want the salvaged response")
			}
			if tc.disabled != "" {
				if _, disabled := ctx.Memory.SessionCaps.DisabledFeatures[tc.disabled]; disabled {
					t.Fatalf("%s was disabled", tc.disabled)
				}
			}
		})
	}
}

func TestOnRecoverSalvagePreservesPlainText(t *testing.T) {
	for _, text := range []string{"not json", "最终答案是 42，虽然格式不对"} {
		if looksLikeProtocolJSON(text) {
			t.Fatalf("plain text classified as protocol json: %q parse=%v extract=%q", text, jsonx.Parse(text), jsonx.ExtractAnswer(text))
		}
		ctx := agents.NewContext()
		ctx.Run.JSONRetries = ctx.Run.MaxJSONRetries
		ctx.LastResponseText = text
		instance := &Agent{Output: func(string) {}}
		events := instance.onRecover(ctx, &agents.Event{Payload: map[string]any{
			"reason": agents.RetryParseError, "detail": "invalid",
		}})
		if len(events) != 1 || events[0].Type != agents.EventAnswerReady {
			t.Fatalf("events = %v", events)
		}
		if ctx.LastAnswer == nil || *ctx.LastAnswer != text {
			got := ""
			if ctx.LastAnswer != nil {
				got = *ctx.LastAnswer
			}
			t.Fatalf("answer = %q, want %q (raw %q)", got, text, ctx.LastResponseText)
		}
	}
}

func TestAgentNativeBatchCompletesBeforeNextRound(t *testing.T) {
	calls := []domain.ToolCall{}
	for index := range 5 {
		calls = append(calls, domain.ToolCall{
			ID: fmt.Sprintf("c%d", index), Name: fmt.Sprintf("probe_%d", index), Arguments: map[string]any{},
		})
	}
	provider := &scriptedProvider{results: []llm.StreamResult{
		{Text: "", ToolCalls: calls, FinishReason: "tool_calls"},
		{Text: "done", FinishReason: "stop"},
	}}
	instance, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": true})
	ran := []string{}
	for index := range 5 {
		name := fmt.Sprintf("probe_%d", index)
		if err := instance.Registry.Register(tools.ToolMeta{Name: name, Enabled: true},
			func(map[string]any) (any, error) {
				ran = append(ran, name)
				return "r", nil
			}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	result, err := instance.Run(context.Background(), "question")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(ran) != 5 {
		t.Fatalf("ran = %v, want all five tools", ran)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(provider.requests))
	}
	toolMessages := 0
	for _, message := range provider.requests[1].Messages {
		if message.Role == "tool" {
			toolMessages++
		}
	}
	if toolMessages != 5 {
		t.Fatalf("second request tool messages = %d, want 5", toolMessages)
	}
	if result.Answer == nil || *result.Answer != "done" {
		t.Fatalf("answer = %v", result.Answer)
	}
}

func TestAgentRunawayGuardsEmitEvents(t *testing.T) {
	var emitted []*agents.Event
	ctx := agents.NewContext()
	ctx.OnEmit = func(event *agents.Event, _ *agents.State, _ *agents.State) {
		emitted = append(emitted, event)
	}
	budget := 100
	ctx.Run.TokenBudget = &budget
	ctx.TotalUsage.InputTokens = 85
	ctx.TotalUsage.OutputTokens = 5
	instance := &Agent{Output: func(string) {}}
	instance.maybeRemindBudget(ctx)
	if ctx.Run.TokenReminders != 1 || len(emitted) != 1 || emitted[0].Type != agents.EventBudgetReminder {
		t.Fatalf("budget reminders=%d events=%v", ctx.Run.TokenReminders, emitted)
	}
	if len(ctx.Messages) != 1 || ctx.Messages[0].Role != "user" {
		t.Fatalf("budget nudge missing: %v", ctx.Messages)
	}
	ctx.Steps = []agents.AgentStep{{
		ToolCalls: []domain.ToolCall{
			{Name: "file_read", Arguments: map[string]any{"path": "a"}},
			{Name: "file_read", Arguments: map[string]any{"path": "a"}},
			{Name: "file_read", Arguments: map[string]any{"path": "a"}},
		},
	}}
	instance.maybeWarnLoop(ctx)
	if ctx.Run.LoopWarnCount != 1 {
		t.Fatalf("loop warnings = %d", ctx.Run.LoopWarnCount)
	}
	found := false
	for _, event := range emitted {
		if event.Type == agents.EventLoopWarning {
			found = true
		}
	}
	if !found {
		t.Fatalf("loop warning event missing: %v", emitted)
	}
}

func TestRecordToolDoneSubagentPayloadCaptured(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(tools.ToolMeta{Name: "subagent_run", Enabled: true}, func(map[string]any) (any, error) {
		return `{"status":"completed","answer":"child answer"}`, nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fixture := newToolFixture(t, registry)
	fixture.ctx.Tool.PendingToolCalls = []domain.ToolCall{{ID: "c1", Name: "subagent_run", Arguments: map[string]any{}}}
	fixture.run()
	if fixture.ctx.Tool.LastSubagentPayload == nil || fixture.ctx.Tool.LastSubagentPayload["answer"] != "child answer" {
		t.Fatalf("subagent payload = %+v", fixture.ctx.Tool.LastSubagentPayload)
	}
}
