package tools

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var boundaryPattern = regexp.MustCompile(`\[不适用\](.+)`)
var boundaryRefPattern = regexp.MustCompile(`用([a-zA-Z_][a-zA-Z0-9_]*)`)

func TestRegisteredToolDescriptions(t *testing.T) {
	cfg := configForToolTests()
	toolkit := &Toolkit{Config: cfg, Workspace: t.TempDir(), NonInteractive: true}
	registry := NewRegistry()
	if err := RegisterCoreTools(registry, toolkit); err != nil {
		t.Fatalf("core tools: %v", err)
	}
	if err := RegisterWebTools(registry, toolkit); err != nil {
		t.Fatalf("web tools: %v", err)
	}
	registerTestTool(t, registry, ToolMeta{Name: "kb_search", Description: "知识库检索。[不适用] 搜索代码(用grep_search)。"}, func(map[string]any) (any, error) {
		return "", nil
	})

	names := map[string]bool{}
	for _, name := range registry.List() {
		names[name] = true
	}
	registry.mu.Lock()
	metas := make([]ToolMeta, 0, len(registry.tools))
	for _, name := range registry.order {
		metas = append(metas, registry.tools[name].meta)
	}
	registry.mu.Unlock()

	for _, meta := range metas {
		if meta.Name == "shell_exec" {
			continue
		}
		if !strings.Contains(meta.Description, "[不适用]") {
			t.Fatalf("%s missing boundary text", meta.Name)
		}
		if count := utf8.RuneCountInString(meta.Description); count > 500 {
			t.Fatalf("%s description too long: %d", meta.Name, count)
		}
		match := boundaryPattern.FindStringSubmatch(meta.Description)
		if match == nil {
			continue
		}
		for _, ref := range boundaryRefPattern.FindAllStringSubmatch(match[1], -1) {
			if !names[ref[1]] {
				t.Fatalf("%s boundary references unknown tool %q", meta.Name, ref[1])
			}
		}
	}
}

func TestRegistryReturnsToolValuesUnchanged(t *testing.T) {
	registry := NewRegistry()
	registerTestTool(t, registry, ToolMeta{Name: "web_search"}, func(map[string]any) (any, error) {
		return map[string]any{"results": []any{map[string]any{"title": "t", "url": "u"}}}, nil
	})
	registerTestTool(t, registry, ToolMeta{Name: "file_read"}, func(map[string]any) (any, error) {
		return "file content", nil
	})
	registerTestTool(t, registry, ToolMeta{Name: "file_write"}, func(map[string]any) (any, error) {
		return map[string]any{"status": "ok", "path": "test.txt"}, nil
	})
	registerTestTool(t, registry, ToolMeta{Name: "fail_tool"}, func(map[string]any) (any, error) {
		return nil, errTestFailure
	})

	value, err := registry.Invoke("web_search", map[string]any{"query": "x"}, "agent")
	if err != nil {
		t.Fatalf("web_search: %v", err)
	}
	if _, ok := value.(map[string]any)["results"]; !ok {
		t.Fatalf("web_search result: %#v", value)
	}
	value, err = registry.Invoke("file_read", map[string]any{"path": "x"}, "agent")
	if err != nil || value != "file content" {
		t.Fatalf("file_read: %v %v", value, err)
	}
	value, err = registry.Invoke("file_write", map[string]any{"path": "test.txt", "content": "hello"}, "agent")
	if err != nil || value.(map[string]any)["status"] != "ok" {
		t.Fatalf("file_write: %v %v", value, err)
	}
	if _, err := registry.Invoke("fail_tool", nil, "agent"); err == nil || !strings.Contains(err.Error(), "tool exploded") {
		t.Fatalf("failure not propagated: %v", err)
	}
}

var errTestFailure = testError("tool exploded")

type testError string

func (e testError) Error() string { return string(e) }
