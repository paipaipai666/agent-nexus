package agent

import (
	"strings"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
)

func TestCompletionAcrossProtocols(t *testing.T) {
	for _, mode := range []string{"native", "json", "prompt"} {
		t.Run(mode, func(t *testing.T) {
			text := "unverified"
			if mode != "native" {
				text = `{"answer":"unverified"}`
			}
			provider := &scriptedProvider{results: []llm.StreamResult{{Text: text}, {Text: text}}}
			a, _, _ := buildAgent(t, provider, map[string]any{"model_tool_calling": mode == "native", "model_json_mode": mode == "json"})
			result, err := a.Run(t.Context(), "请联网搜索最新岗位")
			if err != nil || result.Status != "blocked" || len(provider.requests) != 2 || result.Answer == nil || *result.Answer != "unverified" {
				t.Fatalf("outcome=%+v err=%v", result, err)
			}
			found := false
			for _, m := range provider.requests[1].Messages {
				if m.Role == "user" && strings.Contains(domain.ContentText(m.Content), "完成检查") {
					found = true
				}
			}
			if !found {
				t.Fatal("veto reason missing")
			}
		})
	}
}

func TestCompletionStopHookIsBounded(t *testing.T) {
	p := &scriptedProvider{results: []llm.StreamResult{{Text: "rejected"}, {Text: "rejected"}, {Text: "rejected"}}}
	a, _, _ := buildAgent(t, p, map[string]any{"model_tool_calling": true})
	a.Hooks = newHookManager(t, "agent_stop", "exit 2")
	result, err := a.Run(t.Context(), "hi")
	if err != nil || len(p.requests) != 3 || result.Status != "blocked" || result.Answer == nil || strings.Contains(*result.Answer, "rejected") {
		t.Fatalf("outcome=%+v err=%v", result, err)
	}
}
