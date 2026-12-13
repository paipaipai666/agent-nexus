package integration

import (
	"context"
	"sync/atomic"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/tools"
)

type countedToolProvider struct{ calls atomic.Int32 }

func (p *countedToolProvider) StreamChat(_ context.Context, req llm.Request) (llm.StreamResult, error) {
	if p.calls.Add(1)%2 == 1 {
		return llm.StreamResult{ToolCalls: []domain.ToolCall{{ID: "only", Name: "count_invocation", Arguments: map[string]any{}}}, FinishReason: "tool_calls"}, nil
	}
	req.OnToken("complete", false)
	return llm.StreamResult{Text: "complete", FinishReason: "stop"}, nil
}

func TestSubmissionRetryDoesNotRepeatTool(t *testing.T) {
	r, w, _, _ := newRuntime(t)
	s, err := r.CreateSession("", "", w)
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	provider := &countedToolProvider{}
	setup := func(sess *app.Session) {
		sess.Agent.Client.Provider = provider
		err := sess.Agent.Registry.Register(tools.ToolMeta{Name: "count_invocation", Description: "local counter", RiskLevel: tools.RiskLow, Enabled: true, ParamSchema: map[string]any{"type": "object", "properties": map[string]any{}}}, func(map[string]any) (any, error) {
			count.Add(1)
			return "ok", nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	setup(s)
	submit := func(sess *app.Session) {
		result := sess.RunTurn(t.Context(), "increment counter", "same", "", nil, nil)
		if result.Status != "finished" || result.Answer != "complete" || count.Load() != 1 || provider.calls.Load() != 2 {
			t.Fatalf("result=%+v tool=%d model=%d", result, count.Load(), provider.calls.Load())
		}
	}
	submit(s)
	submit(s)
	r.Close()
	restarted, err := app.NewRuntime(r.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restored, err := restarted.RestoreSession(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	setup(restored)
	submit(restored)
}
