package app

import (
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/memory"
	"agentnexus/internal/skills"
	"context"
	"fmt"
	"strings"
	"testing"
)

type replayModel struct {
	requests []llm.Request
	replies  []llm.StreamResult
}

func (p *replayModel) StreamChat(_ context.Context, req llm.Request) (llm.StreamResult, error) {
	p.requests = append(p.requests, req)
	if len(p.replies) == 0 {
		return llm.StreamResult{Text: "已回复", FinishReason: "stop"}, nil
	}
	r := p.replies[0]
	p.replies = p.replies[1:]
	return r, nil
}
func replayCall(name string, args map[string]any) llm.StreamResult {
	return llm.StreamResult{ToolCalls: []domain.ToolCall{{Name: name, ID: "call_" + name, Arguments: args}}, FinishReason: "tool_calls"}
}
func TestAutomaticSkillBudgetLimits(t *testing.T) {
	rt := portAppRuntime(t, "http://127.0.0.1:1", "offline")
	cfg := *rt.Settings()
	svc := skills.NewService(&skills.Registry{Entries: []skills.Entry{{Namespace: "default", WorkflowID: "lookup", DisplayName: "lookup", Description: "web search engine", Body: strings.Repeat("甲", 500), Enabled: true}}}, "")
	for _, fallback := range []bool{false, true} {
		cfg.SkillAutoRouteLLMFallback = fallback
		for _, capacity := range []int{1000, 10000} {
			prompt, id := skillPrompt(svc, &cfg, capacity, "请联网搜索最新资料", "", nil)
			if id != "" || memory.CountTokens(prompt) > int(float64(capacity)*cfg.SkillContextTokenRatio) || fallback && capacity == 10000 && !strings.Contains(prompt, "default/lookup") {
				t.Errorf("fallback=%t capacity=%d id=%q size=%d", fallback, capacity, id, memory.CountTokens(prompt))
			}
		}
	}
}

func TestMatchedSkillBudgetAndDiscovery(t *testing.T) {
	rt := portAppRuntime(t, "http://127.0.0.1:1", "offline")
	full := strings.Repeat("甲", 3700)
	entries := []skills.Entry{{Namespace: "default", WorkflowID: "lookup", DisplayName: "lookup", Description: "web search engine", Body: full, Enabled: true}}
	for i := range 58 {
		entries = append(entries, skills.Entry{Namespace: "default", WorkflowID: fmt.Sprintf("long-skill-identifier-%d", i), Description: "special purpose", Enabled: true})
	}
	rt.Skills = skills.NewService(&skills.Registry{Entries: entries}, "")
	s := portSession(t, rt, t.TempDir())
	p := &replayModel{}
	s.Agent.Client.Provider = p
	s.RunTurn(t.Context(), "请联网搜索最新资料", "", "", nil, nil)
	if s.SelectedSkill != "default/lookup" || !strings.Contains(fmt.Sprint(p.requests[0].Messages), full) || !strings.Contains(s.Agent.SkillContext, "skill_list") || memory.CountTokens(s.Agent.SkillContext) > 4000 {
		t.Error("expected matched body and catalog fallback within budget")
	}
	list, err := s.Agent.Registry.Invoke("skill_list", nil, "react_agent")
	if err != nil || !strings.Contains(fmt.Sprint(list), "default/long-skill-identifier-57") || strings.Contains(fmt.Sprint(list), full) {
		t.Error("catalog fallback incomplete or contains bodies")
	}
}

func TestMultilingualCatalogPriorities(t *testing.T) {
	rt := portAppRuntime(t, "http://127.0.0.1:1", "offline")
	entries := []skills.Entry{
		{Namespace: "default", WorkflowID: "reader", DisplayName: "reader", Description: "帮我看看这个链接，读一下评论，网页搜索不可用时读取内容", Enabled: true, Body: "reader"},
		{Namespace: "default", WorkflowID: "layout", DisplayName: "layout", Description: "简历、文档排版", Enabled: true, Body: "layout"},
		{Namespace: "default", WorkflowID: "resume", DisplayName: "resume", Description: "简历审计，简历优化，修改简历，简历评价，优化项目经历", Enabled: true, Body: strings.Repeat("甲", 2000)},
		{Namespace: "default", WorkflowID: "lookup", DisplayName: "lookup", Description: "Real-time search engine supporting web search and URL extraction", Enabled: true, Body: "source instructions"},
	}
	for i := range 55 {
		entries = append(entries, skills.Entry{Namespace: "default", WorkflowID: fmt.Sprint("skill-", i), Description: strings.Repeat("冗余描述", 60), Enabled: true})
	}
	rt.Skills = skills.NewService(&skills.Registry{Entries: entries}, "")
	session := portSession(t, rt, t.TempDir())
	for _, tc := range []struct{ question, want string }{
		{"评价一下这几份简历。", "default/resume"},
		{"简历中写的技术栈跟岗位市场一致吗？先别改简历，先去调查一下看看我的说法是否正确", "default/lookup"},
		{"帮我看看这个项目", ""}, {"解释一下这个词", ""}, {"我想优化一下性能", ""},
	} {
		if got := session.SkillRouter(tc.question); got != tc.want {
			t.Errorf("%s selected %q, want %q", tc.question, got, tc.want)
		}
		if !strings.Contains(session.Agent.SkillContext, "default/skill-54") || !strings.Contains(session.Agent.SkillContext, "default/lookup") {
			t.Error("missing catalog entries")
		}
	}
}

func TestSkillsOnWire(t *testing.T) {
	runtime := portAppRuntime(t, "http://127.0.0.1:1", "replay")
	runtime.Skills = skills.NewService(&skills.Registry{Entries: []skills.Entry{
		{Namespace: "default", WorkflowID: "resume-optimizer", DisplayName: "简历优化", Description: "简历审计与优化", Body: "RESUME_BODY", Enabled: true},
		{Namespace: "default", WorkflowID: "anysearch", DisplayName: "anysearch", Description: "Real time search", Body: "SEARCH_BODY", Enabled: true},
	}}, "")
	s := portSession(t, runtime, t.TempDir())
	p := &replayModel{}
	s.Agent.Client.Provider = p
	result := s.RunTurn(t.Context(), "评价一下这几份简历。", "", "", nil, nil)
	if result.Error != "" || len(p.requests) != 1 {
		t.Fatalf("run: %+v", result)
	}
	prompt := fmt.Sprint(p.requests[0].Messages)
	if !strings.Contains(prompt, "RESUME_BODY") || !strings.Contains(prompt, "default/anysearch") || strings.Contains(prompt, "SEARCH_BODY") || !strings.Contains(fmt.Sprint(p.requests[0].Tools), "skill_load") {
		t.Errorf("missing selected skill, catalog or load tool")
	}
	events, _ := runtime.MemoryStore.ListRunEvents(s.ID, result.RunID, 0, 50)
	selected := false
	for _, e := range events {
		if e.EventType == "skill_auto_selected" && e.Payload["skill"] == "default/resume-optimizer" {
			selected = true
		}
	}
	if !selected {
		t.Error("missing routing event")
	}
	p.replies = []llm.StreamResult{replayCall("skill_load", map[string]any{"id": "default/anysearch"})}
	result = s.RunTurn(t.Context(), "查一下岗位市场", "", "", nil, nil)
	if len(p.requests) != 3 || strings.Contains(fmt.Sprint(p.requests[1].Messages), "RESUME_BODY") || s.SelectedSkill != "" {
		t.Error("stale automatic skill")
	}
	if len(p.requests) != 3 || !strings.Contains(fmt.Sprint(p.requests[2].Messages), "SEARCH_BODY") {
		t.Error("missing loaded skill")
	}
	runtime.Skills.SetEnabled("anysearch", false)
	if _, err := s.Agent.Registry.Invoke("skill_load", map[string]any{"id": "anysearch"}, "react_agent"); err == nil {
		t.Error("loaded disabled skill")
	}
	if runtime.Skills.Context("anysearch") != "" {
		t.Error("disabled skill leaked via context")
	}
}
