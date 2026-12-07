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
	longTerm, err := memory.NewLongTerm(manager.DB, 100, 90, nil)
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

func TestMemorySaveAndSearchRoundTrip(t *testing.T) {
	toolkit, _ := newMemoryToolkit(t, t.TempDir())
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
	empty, err := toolkit.MemorySearch(map[string]any{"query": "完全无关的内容"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !strings.Contains(empty.(string), "未找到相关记忆") {
		t.Fatalf("empty search %q", empty)
	}
	found, err := toolkit.MemorySearch(map[string]any{"query": "用户喜欢周杰伦的音乐", "category": "user_preference"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	text, _ := found.(string)
	if !strings.Contains(text, "相关记忆") || !strings.Contains(text, "周杰伦") {
		t.Fatalf("search result %q", text)
	}
	if !strings.Contains(text, "preference") {
		t.Fatalf("category migration missing: %q", text)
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
	if !strings.Contains(value.(string), "已保存到项目记忆") {
		t.Fatalf("project save result %q", value)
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
	if value, _ := toolkit.MemorySearch(map[string]any{"query": "x"}); !strings.Contains(value.(string), "长期记忆不可用") {
		t.Fatalf("search: %v", value)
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

func TestDiversifyMemoryResultsKeepsCategoriesAndLimit(t *testing.T) {
	results := []map[string]any{
		{"id": 1, "category": "fact"},
		{"id": 2, "category": "fact"},
		{"id": 3, "category": "preference"},
		{"id": 4, "category": "fact"},
		{"id": 5, "category": "note"},
	}
	diversified := diversifyMemoryResults(results, 3)
	if len(diversified) != 3 {
		t.Fatalf("limit not applied: %+v", diversified)
	}
	got := []any{diversified[0]["id"], diversified[1]["id"], diversified[2]["id"]}
	if got[0] != any(1) || got[1] != any(3) || got[2] != any(5) {
		t.Fatalf("diversity order: %v", got)
	}
	if len(diversifyMemoryResults(results[:2], 5)) != 2 {
		t.Fatalf("short slice changed")
	}
}

func TestEntityQueryKeywords(t *testing.T) {
	for _, query := range []string{"我叫什么名字", "你住在哪里", "他的邮箱是什么"} {
		if !isEntityQuery(query) {
			t.Fatalf("%q not detected", query)
		}
	}
	for _, query := range []string{"如何实现排序", "今天天气"} {
		if isEntityQuery(query) {
			t.Fatalf("%q false positive", query)
		}
	}
}
