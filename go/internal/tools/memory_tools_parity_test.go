package tools

import (
	"strings"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

func newMemoryToolkit(t *testing.T, workspace string) (*Toolkit, *memory.Manager) {
	t.Helper()
	cfg := config.Default()
	manager, err := store.OpenMemory(t.TempDir() + "/memory.db")
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	t.Cleanup(func() { manager.Close() })
	longTerm, err := memory.NewLongTerm(manager.DB, 100, 90)
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	settings := cfg
	mem := memory.NewManager(&settings, "session", workspace, memory.NewShortTerm(20, 0, ""), longTerm, nil)
	return &Toolkit{Config: &settings, Workspace: workspace, Memory: mem, NonInteractive: true}, mem
}

func TestMemorySaveValidation(t *testing.T) {
	toolkit, _ := newMemoryToolkit(t, t.TempDir())
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"too_short", map[string]any{"content": "abc"}, "内容太短"},
		{"invalid_scope", map[string]any{"content": "这是一个足够长的内容", "scope": "team"}, "无效 scope"},
		{"invalid_category", map[string]any{"content": "这是一个足够长的内容", "category": "bogus"}, "无效分类"},
		{"invalid_project_kind", map[string]any{"content": "这是一个足够长的内容", "scope": "project", "kind": "bogus"}, "无效 kind"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			value, err := toolkit.MemorySave(testCase.params)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if text, _ := value.(string); !strings.Contains(text, testCase.want) {
				t.Fatalf("result %q want %q", text, testCase.want)
			}
		})
	}
}

func TestMemorySaveRoundTrip(t *testing.T) {
	toolkit, mem := newMemoryToolkit(t, t.TempDir())
	value, err := toolkit.MemorySave(map[string]any{
		"content":    "用户喜欢周杰伦的音乐",
		"category":   "user_preference",
		"importance": 3,
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !strings.Contains(value.(string), "已保存 [preference]") {
		t.Fatalf("save result %q", value)
	}
	rows, err := mem.LongTerm.ListRecent(10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	if rows[0]["content"] != "用户喜欢周杰伦的音乐" || rows[0]["category"] != "preference" {
		t.Fatalf("stored row %+v", rows[0])
	}
	if importance, _ := rows[0]["importance"].(float64); importance != 1 {
		t.Fatalf("importance clamped %+v", rows[0])
	}
}

func TestMemorySaveProjectScope(t *testing.T) {
	workspace := t.TempDir()
	toolkit, mem := newMemoryToolkit(t, workspace)
	value, err := toolkit.MemorySave(map[string]any{
		"content": "构建使用 go test ./...", "scope": "project", "kind": "memo", "tags": "go,build",
	})
	if err != nil {
		t.Fatalf("project save: %v", err)
	}
	if !strings.Contains(value.(string), "待用户确认") || strings.Contains(mem.InitSession(""), "go test ./...") {
		t.Fatalf("project memory published before approval: %q", value)
	}
	proposals, err := mem.LongTerm.ListPending("pending", 1, workspace)
	if err != nil || len(proposals) != 1 {
		t.Fatalf("missing proposal: %v %v", proposals, err)
	}
	approved, err := mem.LongTerm.ApprovePending(proposals[0]["id"].(int64))
	if err != nil || approved["status"] != "approved" {
		t.Fatalf("approve: %v %v", approved, err)
	}
	if mem.Project == nil {
		t.Fatalf("project memory missing")
	}
	context, _ := toolkit.MemoryProjectStatus(map[string]any{})
	if !strings.Contains(context.(string), "go test ./...") {
		t.Fatalf("project status %q", context)
	}
	if _, err := mem.Project.AddEntry("decision", "use go", ""); err != nil {
		t.Fatalf("add decision: %v", err)
	}
	value, err = toolkit.MemorySave(map[string]any{
		"content": "完成一次构建验证", "scope": "project", "kind": "log",
	})
	if err != nil || !strings.Contains(value.(string), "已保存到项目记忆 [log]") {
		t.Fatalf("log save: %v %v", value, err)
	}
}

func TestMemoryUnavailable(t *testing.T) {
	toolkit := &Toolkit{Config: configForToolTests()}
	if value, _ := toolkit.MemorySave(map[string]any{"content": "这是一个足够长的内容"}); !strings.Contains(value.(string), "长期记忆不可用") {
		t.Fatalf("save: %v", value)
	}
	if value, _ := toolkit.MemorySave(map[string]any{"content": "这是一个足够长的内容", "scope": "project"}); !strings.Contains(value.(string), "项目记忆不可用") {
		t.Fatalf("project save: %v", value)
	}
	if value, _ := toolkit.MemoryProjectStatus(map[string]any{}); !strings.Contains(value.(string), "项目记忆不可用") {
		t.Fatalf("status: %v", value)
	}
}

func TestMemoryProjectStatusEmpty(t *testing.T) {
	toolkit, _ := newMemoryToolkit(t, t.TempDir())
	value, err := toolkit.MemoryProjectStatus(map[string]any{})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(value.(string), "项目记忆为空") {
		t.Fatalf("empty project status %q", value)
	}
}
