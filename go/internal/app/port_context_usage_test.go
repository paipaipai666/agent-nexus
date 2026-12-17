package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/agent"
	"agentnexus/internal/config"
	"agentnexus/internal/memory"
	"agentnexus/internal/store"
)

// Ports tests/unit/test_context_usage.py against Session.ContextUsage.
// The Python module also tests ReAct runtime API wiring and compaction
// thresholds; Go has no equivalents inside the app package.
func openUsageStore(t *testing.T) *store.MemoryStore {
	t.Helper()
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { memoryStore.Close() })
	return memoryStore
}

func usageSession(id string, memoryStore *store.MemoryStore) *Session {
	return &Session{ID: id, Version: &store.VersionManager{Store: memoryStore, SessionID: id}}
}

func TestContextUsageCategorySumsPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	messages := []map[string]any{
		{"role": "system", "content": "hello world"},
		{"role": "user", "content": "hello"},
		{"role": "tool", "content": "world"},
	}
	if err := memoryStore.RecordSnapshot("s1", "run-1", 0, messages); err != nil {
		t.Fatalf("record snapshot: %v", err)
	}
	report := usageSession("s1", memoryStore).ContextUsage(100)
	if report == nil {
		t.Fatalf("missing report")
	}
	categories := report["categories"].(map[string]int)
	wantSystem := 3 + 4 + memory.CountTokens("hello world")
	wantConversation := 4 + memory.CountTokens("hello")
	wantToolResults := 4 + memory.CountTokens("world")
	if categories["system_prompt"] != wantSystem {
		t.Fatalf("system_prompt %d want %d", categories["system_prompt"], wantSystem)
	}
	if categories["conversation"] != wantConversation {
		t.Fatalf("conversation %d want %d", categories["conversation"], wantConversation)
	}
	if categories["tool_results"] != wantToolResults {
		t.Fatalf("tool_results %d want %d", categories["tool_results"], wantToolResults)
	}
	for _, empty := range []string{"tools", "mcp", "skills", "memory"} {
		if categories[empty] != 0 {
			t.Fatalf("%s %d", empty, categories[empty])
		}
	}
	sum := 0
	for _, value := range categories {
		sum += value
	}
	if used := report["used_tokens"].(int); used != sum || used != wantSystem+wantConversation+wantToolResults {
		t.Fatalf("used %d sum %d", used, sum)
	}
	if free := report["free_tokens"].(int); free != 100-report["used_tokens"].(int) {
		t.Fatalf("free %d", free)
	}
	if report["estimated"] != true || report["has_images"] != false {
		t.Fatalf("flags %+v", report)
	}
}

func TestContextUsageImagesAndOverflowPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	messages := []map[string]any{
		{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "hello"},
			map[string]any{"type": "image_url", "image_url": map[string]any{
				"url": "data:image/png;base64," + strings.Repeat("abc", 1000),
			}},
		}},
	}
	if err := memoryStore.RecordSnapshot("s1", "run-1", 0, messages); err != nil {
		t.Fatalf("record snapshot: %v", err)
	}
	report := usageSession("s1", memoryStore).ContextUsage(5)
	if report == nil {
		t.Fatalf("missing report")
	}
	if report["has_images"] != true {
		t.Fatalf("has_images %v", report["has_images"])
	}
	if free := report["free_tokens"].(int); free != 0 {
		t.Fatalf("overflow free %d", free)
	}
	categories := report["categories"].(map[string]int)
	if categories["conversation"] != 4 || categories["system_prompt"] != 3 {
		t.Fatalf("categories %+v", categories)
	}
}

func TestContextUsageUnknownSessionPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	if err := memoryStore.RecordSnapshot("known", "run-1", 0, []map[string]any{{"role": "user", "content": "hello"}}); err != nil {
		t.Fatalf("record snapshot: %v", err)
	}
	if report := usageSession("unknown", memoryStore).ContextUsage(100); report != nil {
		t.Fatalf("unknown session leaked context: %+v", report)
	}
	if report := usageSession("known", openUsageStore(t)).ContextUsage(100); report != nil {
		t.Fatalf("session without snapshot returned %+v", report)
	}
}

func TestContextUsageSkillMCPCategoriesPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	skillContext := "== 技能 ==\nreview workflow"
	mcpContext := "== MCP demo capabilities ==\nresources:\n - file: memory://x"
	system := "base prompt\n" + skillContext + "\n" + mcpContext
	if err := memoryStore.RecordSnapshot("s1", "run-1", 0, []map[string]any{{"role": "system", "content": system}}); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	session := usageSession("s1", memoryStore)
	session.Agent = &agent.Agent{SkillContext: skillContext, MCPContext: mcpContext}
	categories := session.ContextUsage(1000)["categories"].(map[string]int)
	if categories["skills"] != memory.CountTokens(skillContext) || categories["mcp"] != memory.CountTokens(mcpContext) {
		t.Fatalf("categories = %v", categories)
	}
	if categories["system_prompt"] >= 4+memory.CountTokens(system) {
		t.Fatalf("system prompt not reduced: %v", categories)
	}
}

func TestCompactionEffectiveThresholdPort(t *testing.T) {
	manager := &memory.Manager{ShortTerm: memory.NewShortTerm(50, 0, "")}
	engine := memory.NewCompactionEngine(manager)
	engine.CompactThreshold = 1000
	if threshold := engine.EffectiveThreshold(); threshold != 1000 {
		t.Fatalf("threshold = %d", threshold)
	}
	engine.SnipFreedTokens = 300
	if threshold := engine.EffectiveThreshold(); threshold != 700 {
		t.Fatalf("freed threshold = %d", threshold)
	}
	engine.SnipFreedTokens = 900
	if threshold := engine.EffectiveThreshold(); threshold != 500 {
		t.Fatalf("floor threshold = %d", threshold)
	}
}

func TestCompactionProjectionPort(t *testing.T) {
	settings := config.Default()
	manager := &memory.Manager{Settings: &settings, ShortTerm: memory.NewShortTerm(50, 0, "")}
	engine := memory.NewCompactionEngine(manager)
	engine.CtxMax = 10
	long := strings.Repeat("x", 1500)
	manager.ShortTerm.Append("user", long, nil)
	messages := []map[string]any{
		{"role": "assistant", "content": long},
		{"role": "user", "content": "a"}, {"role": "user", "content": "b"},
		{"role": "user", "content": "c"}, {"role": "user", "content": "d"},
	}
	projected := engine.BuildProjection(messages)
	if !strings.Contains(projected[0]["content"].(string), "投影截断") {
		t.Fatalf("projection = %q", projected[0]["content"])
	}
}

func TestReflectMemoryNotEnoughNotesPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	longTerm, err := memory.NewLongTerm(memoryStore.DB, 100, 30)
	if err != nil {
		t.Fatalf("new long term: %v", err)
	}
	if _, err := store.NewVersionManager(memoryStore, "s1", ".", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := longTerm.SaveText("s1", "唯一一条笔记内容", "note", 0.6, nil); err != nil {
		t.Fatalf("save note: %v", err)
	}
	settings := config.Default()
	runtime := &Runtime{Config: &settings, MemoryStore: memoryStore, ltm: longTerm}
	result := runtime.ReflectMemory(30, 50)
	if result["memories_reviewed"] != 1 {
		t.Fatalf("memories_reviewed %+v", result)
	}
	if result["patterns_found"] != 0 || result["patterns_saved"] != 0 || result["patterns_proposed"] != 0 {
		t.Fatalf("patterns %+v", result)
	}
	reason, _ := result["reason"].(string)
	if !strings.Contains(reason, "Not enough") {
		t.Fatalf("reason %q", reason)
	}
	if stats, _ := longTerm.StatsDetailed(); stats["pending"].(int) != 0 {
		t.Fatalf("unexpected pending rows %+v", stats)
	}
}

func TestReflectMemoryProposalPort(t *testing.T) {
	memoryStore := openUsageStore(t)
	longTerm, err := memory.NewLongTerm(memoryStore.DB, 100, 30)
	if err != nil {
		t.Fatalf("long term: %v", err)
	}
	if _, err := store.NewVersionManager(memoryStore, "s1", ".", ""); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 6; index++ {
		if _, err := longTerm.SaveText("s1", "用户偏好简洁回答 "+strconv.Itoa(index)+" 的训练记录", "note", 0.8, nil); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	prompted := false
	settings := config.Default()
	runtime := &Runtime{
		Config: &settings, MemoryStore: memoryStore, ltm: longTerm,
		ReflectionLLM: func(prompt string) (string, error) {
			prompted = true
			if !strings.Contains(prompt, "用户偏好简洁回答") {
				t.Fatalf("prompt missing memories: %s", prompt)
			}
			return `{"patterns":[{"content":"用户长期偏好简洁回答","source_ids":[1,2],"scope":"user","category":"preference","kind":"memo","importance":0.9},{"content":"用户长期偏好简洁回答","source_ids":[1,2],"scope":"user","category":"preference","kind":"memo","importance":0.9}]}`, nil
		},
	}
	result := runtime.ReflectMemory(30, 50)
	if !prompted {
		t.Fatal("reflection LLM not called")
	}
	if result["patterns_found"] != 2 || result["patterns_proposed"] != 1 {
		t.Fatalf("result = %+v", result)
	}
	stats, _ := longTerm.StatsDetailed()
	if stats["pending"].(int) != 1 {
		t.Fatalf("pending = %v", stats["pending"])
	}
}
