package app

import (
	"agentnexus/internal/llm"
	"agentnexus/internal/tools"
	"strings"
	"testing"
)

func TestCompletionChecks(t *testing.T) {
	answer := llm.StreamResult{Text: "基于已有知识回答", FinishReason: "stop"}
	search := replayCall("web_search", map[string]any{"query": "jobs"})
	fetch := replayCall("web_fetch", map[string]any{"urls": []any{"https://example.invalid"}})
	for _, tc := range []struct {
		name, question, status string
		replies                []llm.StreamResult
		calls                  int
	}{
		{"simple", "你好", "finished", nil, 1},
		{"offline allowed", "不要联网，解释一下网络搜索", "finished", nil, 1},
		{"local investigation", "帮我调查一下这个项目", "finished", nil, 1},
		{"missing evidence after local lookup", "请联网查岗位市场", "partial", []llm.StreamResult{replayCall("file_list", map[string]any{}), answer, answer}, 3},
		{"unverified citation", "请联网调查岗位情况", "partial", []llm.StreamResult{replayCall("public_search", map[string]any{}), answer, answer}, 3},
		{"missing evidence", "请联网调查岗位情况", "blocked", []llm.StreamResult{answer, answer, answer}, 2},
		{"missing provider", "请先去调查一下看看我的说法是否正确", "blocked", []llm.StreamResult{search, fetch, answer, answer}, 4},
		{"independent source", "请联网调查岗位情况", "finished", []llm.StreamResult{search, answer, replayCall("public_search", map[string]any{}), {Text: "查到岗位 https://example.org/jobs"}}, 4},
		{"todo", "整理任务", "partial", []llm.StreamResult{replayCall("todo_add", map[string]any{"description": "check"}), answer, answer}, 3},
		{"missing file", "读取文件", "blocked", []llm.StreamResult{replayCall("file_read", map[string]any{"path": "missing"}), answer, answer}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := portAppRuntime(t, "http://127.0.0.1:1", "replay")
			s := portSession(t, rt, t.TempDir())
			p := &replayModel{replies: tc.replies}
			s.Agent.Client.Provider = p
			if err := s.Agent.Registry.Register(tools.ToolMeta{Name: "public_search", SourceType: "mcp", Enabled: true, ReadOnly: true}, func(map[string]any) (any, error) { return "https://example.org/jobs", nil }); err != nil {
				t.Fatal(err)
			}
			result := s.RunTurn(t.Context(), tc.question, "", "", nil, nil)
			if result.Status != tc.status || len(p.requests) != tc.calls || s.Recovery()["status"] != tc.status {
				t.Fatalf("status=%s calls=%d want %s/%d", result.Status, len(p.requests), tc.status, tc.calls)
			}
			if tc.status != "finished" && s.Recovery()["reason"] == "" {
				t.Error("missing completion reason")
			}
			if tc.name == "missing provider" {
				rows, _ := rt.MemoryDB().ListEvents(s.ID, 0, 100)
				var failed, veto int
				for _, e := range rows {
					if e.EventType == "tool_done" && e.Payload["error"] == true && e.Payload["error_code"] == "UNSUPPORTED" {
						failed++
					}
					if e.Payload["event"] == "ANSWER_VETOED" {
						veto++
					}
				}
				if failed != 2 || veto != 1 {
					t.Errorf("failed=%d veto=%d", failed, veto)
				}
				if !strings.Contains(p.requests[3].Messages[len(p.requests[3].Messages)-1].Content.(string), "来源") {
					t.Error("no actionable nudge")
				}
			}
		})
	}
}
