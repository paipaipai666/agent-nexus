package memory

import (
	"math"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

// Ports tests/unit/test_memory_extraction.py, test_memory_admission.py,
// test_memory_search.py and test_memory_save.py against the Go primitives.

func TestIterMemoryItemsOrderingAndCategoryPort(t *testing.T) {
	data := map[string]any{
		"note":       []any{"prefers dark mode"},
		"preference": []any{"likes Python"},
		"fact":       []any{"uses VSCode"},
	}
	items := iterMemoryItems(data)
	if len(items) != 3 {
		t.Fatalf("items %+v", items)
	}
	want := []struct {
		category   string
		importance float64
		content    string
	}{
		{"fact", 0.85, "uses VSCode"},
		{"preference", 0.9, "likes Python"},
		{"note", 0.7, "prefers dark mode"},
	}
	for index, expected := range want {
		item := items[index]
		if item.category != expected.category || item.content != expected.content || item.importance != expected.importance {
			t.Fatalf("item %d %+v want %+v", index, item, expected)
		}
	}
}

func TestIterMemoryItemsSkipsUnknownValuesPort(t *testing.T) {
	items := iterMemoryItems(map[string]any{
		"fact":       []any{42, map[string]any{"content": 42}, map[string]any{"content": "  valid fact  "}},
		"preference": []any{map[string]any{"text": "likes tea"}},
	})
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for _, item := range items {
		if item.content != "valid fact" && item.content != "likes tea" {
			t.Fatalf("unexpected content %q", item.content)
		}
	}
}

func TestExtractionPrimitiveAPIGapsPort(t *testing.T) {
	t.Run("extract_xml_tag", func(t *testing.T) {
		if got := ExtractXMLTag("<memory>preference</memory>", "memory"); got != "preference" {
			t.Fatalf("tag = %q", got)
		}
		if got := ExtractXMLTag("none", "memory"); got != "" {
			t.Fatalf("missing = %q", got)
		}
	})
	t.Run("check_conflict", func(t *testing.T) {
		if !CheckConflict(&testCompleter{response: "矛盾"}, "旧偏好", "新偏好", "", "") {
			t.Fatal("conflict not detected")
		}
		if CheckConflict(&testCompleter{response: "不矛盾"}, "旧偏好", "新偏好", "", "") {
			t.Fatal("non-conflict reported")
		}
	})
	t.Run("extract_and_save_memories pipeline", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		completer := &testCompleter{response: `{"preference":["用户喜欢简洁的回答"],"fact":["用户住在上海"]}`}
		saved := ExtractAndSaveMemories(completer, longTerm, "pipeline", "记住我的偏好", "好的", nil)
		if saved != 2 {
			t.Fatalf("saved = %d", saved)
		}
		again := ExtractAndSaveMemories(completer, longTerm, "pipeline", "记住我的偏好", "好的", nil)
		if again != 2 {
			t.Fatalf("second pass saved = %d", again)
		}
		stats, err := longTerm.StatsDetailed()
		if err != nil {
			t.Fatalf("stats: %v", err)
		}
		if stats["total"].(int) != 2 {
			t.Fatalf("exact duplicates must not create rows: %+v", stats)
		}
	})
}

func TestExtractionWhitelistAdditionalSignalsPort(t *testing.T) {
	settings := config.Default()
	manager := &Manager{Settings: &settings}
	accepted := []string{
		"我的名字是李雷",
		"我不喜欢吃辣",
		"我永远用 vim",
		"以后都叫我老王",
	}
	for _, question := range accepted {
		if got := manager.shouldExtractRules(question, "好的"); got != "yes" {
			t.Fatalf("%q: got %q", question, got)
		}
	}
	rejected := []string{
		"这个功能怎么实现？",
		"能帮我搜一下吗",
	}
	for _, question := range rejected {
		if got := manager.shouldExtractRules(question, "这是一个足够长的回答内容"); got != "no" {
			t.Fatalf("%q: got %q", question, got)
		}
	}
}

func TestLongTermSaveContextMetadataPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	context := "推荐歌曲时用户否定了莫文蔚、选择周杰伦"
	if _, err := longTerm.SaveText("s1", "用户喜欢周杰伦", "preference", 0.9, map[string]any{"context": context}); err != nil {
		t.Fatalf("save: %v", err)
	}
	var metadata string
	if err := longTerm.DB.QueryRow("SELECT metadata_json FROM long_term_memories WHERE content = ?", "用户喜欢周杰伦").Scan(&metadata); err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if !strings.Contains(metadata, context) {
		t.Fatalf("metadata_json %q", metadata)
	}
}

func TestLongTermSaveDedupBoostsImportancePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	if _, err := longTerm.SaveText("s", "用户喜欢简洁的回答", "preference", 0.9, nil); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if _, err := longTerm.SaveText("s", "用户喜欢简洁的回答", "preference", 0.8, nil); err != nil {
		t.Fatalf("second save: %v", err)
	}
	rows, err := longTerm.ListRecent(10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v: %v", rows, err)
	}
	importance, _ := rows[0]["importance"].(float64)
	if math.Abs(importance-0.95) > 1e-9 {
		t.Fatalf("importance %v", importance)
	}
}

func TestLongTermSaveEmptyCategoryDefaultsPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	if _, err := longTerm.SaveText("s", "默认分类的内容", "", 0.5, nil); err != nil {
		t.Fatalf("save: %v", err)
	}
	stats, err := longTerm.StatsDetailed()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["by_category"].(map[string]int)["general"] != 1 {
		t.Fatalf("by_category %+v", stats["by_category"])
	}
}
