package memory

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

func openPortLongTerm(t *testing.T) (*store.MemoryStore, *LongTerm) {
	t.Helper()
	memoryStore, err := store.OpenMemory(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	t.Cleanup(func() { memoryStore.Close() })
	longTerm, err := NewLongTerm(memoryStore.DB, 1000, 90, nil)
	if err != nil {
		t.Fatalf("new long term: %v", err)
	}
	return memoryStore, longTerm
}

func TestParseMemoryPayloadPort(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantKey string
	}{
		{"valid", `{"preference": ["likes Python"]}`, "preference"},
		{"fenced", "```json\n{\"preference\": [\"likes Python\"]}\n```", "preference"},
		{"invalid", `not json at all`, ""},
		{"empty", ``, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := parseMemoryPayload(tc.input)
			if tc.wantKey == "" {
				if len(data) != 0 {
					t.Fatalf("expected empty payload, got %+v", data)
				}
				return
			}
			items, ok := data[tc.wantKey].([]any)
			if !ok || len(items) != 1 || items[0] != "likes Python" {
				t.Fatalf("payload %+v", data)
			}
		})
	}
}

func TestIterMemoryItemsPort(t *testing.T) {
	data := map[string]any{
		"preference": []any{
			"likes Python",
			map[string]any{"content": "用户喜欢周杰伦", "context": "推荐歌曲时用户否定了莫文蔚、选择周杰伦"},
		},
		"fact": []any{
			map[string]any{"text": "uses VSCode"},
			"hi",
		},
		"note": []any{"prefers dark mode"},
	}
	items := iterMemoryItems(data)
	if len(items) != 4 {
		t.Fatalf("items %+v", items)
	}
	seen := map[string]memoryItem{}
	for _, item := range items {
		seen[item.content] = item
	}
	if seen["likes Python"].importance != 0.9 || seen["likes Python"].category != "preference" {
		t.Fatalf("string item %+v", seen["likes Python"])
	}
	if seen["uses VSCode"].category != "fact" || seen["uses VSCode"].importance != 0.85 {
		t.Fatalf("text item %+v", seen["uses VSCode"])
	}
	if seen["用户喜欢周杰伦"].metadata["context"] != "推荐歌曲时用户否定了莫文蔚、选择周杰伦" {
		t.Fatalf("context item %+v", seen["用户喜欢周杰伦"])
	}
	if seen["prefers dark mode"].category != "note" || seen["prefers dark mode"].importance != 0.7 {
		t.Fatalf("note item %+v", seen["prefers dark mode"])
	}
	if _, ok := seen["hi"]; ok {
		t.Fatalf("short item should be skipped")
	}
	if len(iterMemoryItems(map[string]any{})) != 0 {
		t.Fatalf("empty payload should produce no items")
	}
}

func TestEmbeddingTextPort(t *testing.T) {
	cases := []struct {
		name    string
		context map[string]any
		want    string
	}{
		{"content only", nil, "用户喜欢周杰伦"},
		{"empty context", map[string]any{"context": ""}, "用户喜欢周杰伦"},
		{"concatenates context", map[string]any{"context": "推荐歌曲时否定了莫文蔚"}, "用户喜欢周杰伦\n推荐歌曲时否定了莫文蔚"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := embeddingText("用户喜欢周杰伦", tc.context); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

type portCountingCompleter struct {
	response string
	calls    int
}

func (c *portCountingCompleter) Complete(string) (string, error) {
	c.calls++
	return c.response, nil
}

func TestManagerShouldExtractRulesPort(t *testing.T) {
	cases := []struct {
		question string
		answer   string
		want     string
	}{
		{"记住我不吃香菜", "好的", "yes"},
		{"我叫张伟", "好的", "yes"},
		{"我是一个后端工程师", "好的", "yes"},
		{"我喜欢简洁的回答", "好的", "yes"},
		{"我讨厌无意义的道歉", "好的", "yes"},
		{"以后回答简短一点", "好的", "yes"},
		{"别再用 npm 了", "好的", "yes"},
		{"我总是先写测试", "好的", "yes"},
		{"我习惯用 Docker 部署", "好的", "yes"},
		{"我偏好函数式编程", "好的", "yes"},
		{"这个怎么用？", "这是一个足够长的回答内容", "no"},
		{"Python 列表排序怎么做?", "这是一个足够长的回答内容", "no"},
		{"它能处理并发吗", "这是一个足够长的回答内容", "no"},
		{"需要我确认呢", "这是一个足够长的回答内容", "no"},
		{"帮我移一下文件", "已移动", "no"},
		{"部署这个服务", "已完成部署，共 3 个实例", "uncertain"},
	}
	settings := config.Default()
	manager := &Manager{Settings: &settings}
	for _, tc := range cases {
		t.Run(tc.question, func(t *testing.T) {
			if got := manager.shouldExtractRules(tc.question, tc.answer); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestManagerShouldExtractGatePort(t *testing.T) {
	cases := []struct {
		name     string
		gate     bool
		question string
		answer   string
		response string
		want     bool
		wantCall bool
	}{
		{"uncertain denied without llm", false, "部署这个服务", "已完成部署，共 3 个实例", "yes", false, false},
		{"gate opt in accepts", true, "部署这个服务", "已完成部署，共 3 个实例", "yes", true, true},
		{"strong signal routed through gate", true, "我喜欢简洁的回答", "好的", "yes", true, true},
		{"gate rejects strong signal pollution", true, "代码注释里出现了'记住'两个字，确认下是不是误提交", "好的，已处理", "no", false, true},
		{"strong signal auto admits when gate disabled", false, "我喜欢简洁的回答", "好的", "no", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := config.Default()
			settings.MemoryLLMGate = tc.gate
			completer := &portCountingCompleter{response: tc.response}
			manager := &Manager{Settings: &settings, LLM: completer}
			if got := manager.shouldExtract(tc.question, tc.answer); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			if (completer.calls > 0) != tc.wantCall {
				t.Fatalf("llm calls %d wantCall %v", completer.calls, tc.wantCall)
			}
		})
	}
}

func TestManagerExtractionDedupAndNoSupersedePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	fake := &portCountingCompleter{response: `{"preference": ["用户喜欢简洁的回答风格"]}`}
	manager := NewManager(&settings, "s", "", NewShortTerm(50, 0, ""), longTerm, fake)
	manager.runExtraction("记住我喜欢简洁的回答", "好的")
	if fake.calls != 1 {
		t.Fatalf("llm calls %d", fake.calls)
	}
	manager.runExtraction("记住我喜欢简洁的回答", "好的")
	stats, err := longTerm.StatsDetailed()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["total"].(int) != 1 || stats["superseded"].(int) != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestLongTermPendingApprovalPort(t *testing.T) {
	t.Run("add and list", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		pendingID, err := longTerm.AddPending("用户偏好简洁回答", "user", "", "", "preference", 0.8, "curator", nil)
		if err != nil || pendingID == 0 {
			t.Fatalf("add pending: %v %v", pendingID, err)
		}
		rows, err := longTerm.ListPending("", 10)
		if err != nil || len(rows) != 1 {
			t.Fatalf("list pending: %v %v", rows, err)
		}
		if rows[0]["content"] != "用户偏好简洁回答" || rows[0]["status"] != "pending" {
			t.Fatalf("pending row %+v", rows[0])
		}
	})

	t.Run("approve user scope saves", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		pendingID, _ := longTerm.AddPending("归纳后的用户偏好", "user", "", "", "preference", 0.85, "curator", nil)
		result, err := longTerm.ApprovePending(pendingID)
		if err != nil || result["status"] != "approved" || result["scope"] != "user" {
			t.Fatalf("approve: %v %v", result, err)
		}
		pending, _ := longTerm.GetPending(pendingID)
		if pending["status"] != "approved" {
			t.Fatalf("pending status %+v", pending)
		}
		stats, _ := longTerm.StatsDetailed()
		if stats["total"].(int) != 1 || stats["by_category"].(map[string]int)["preference"] != 1 {
			t.Fatalf("stats %+v", stats)
		}
	})

	t.Run("approve project scope writes memo", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		workspace := t.TempDir()
		pendingID, _ := longTerm.AddPending("构建命令是 just build", "project", workspace, "memo", "", 0.8, "curator", nil)
		result, err := longTerm.ApprovePending(pendingID)
		if err != nil || result["status"] != "approved" || result["scope"] != "project" {
			t.Fatalf("approve: %v %v", result, err)
		}
		raw, err := os.ReadFile(filepath.Join(workspace, projectDirName, "memo.md"))
		if err != nil || !strings.Contains(string(raw), "just build") {
			t.Fatalf("memo %q: %v", raw, err)
		}
	})

	t.Run("approve twice rejected", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		pendingID, _ := longTerm.AddPending("某条偏好", "user", "", "", "fact", 0.8, "curator", nil)
		if result, _ := longTerm.ApprovePending(pendingID); result["status"] != "approved" {
			t.Fatalf("first approve %+v", result)
		}
		if result, _ := longTerm.ApprovePending(pendingID); result["status"] != "error" {
			t.Fatalf("second approve %+v", result)
		}
	})

	t.Run("approve missing id", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		if result, _ := longTerm.ApprovePending(99999); result["status"] != "error" {
			t.Fatalf("missing approve %+v", result)
		}
	})

	t.Run("add pending dedup", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		first, err := longTerm.AddPending("重复内容", "user", "", "", "fact", 0.8, "curator", nil)
		if err != nil || first == 0 {
			t.Fatalf("first: %v %v", first, err)
		}
		second, err := longTerm.AddPending("重复内容", "user", "", "", "fact", 0.8, "curator", nil)
		if err != nil || second != 0 {
			t.Fatalf("duplicate: %v %v", second, err)
		}
	})

	t.Run("approve supersedes source ids", func(t *testing.T) {
		_, longTerm := openPortLongTerm(t)
		source, err := longTerm.SaveText("s", "旧事实", "fact", 0.6, nil)
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		pending, _ := longTerm.AddPending("新事实", "user", "", "", "fact", 0.9, "curator", []int64{source})
		result, err := longTerm.ApprovePending(pending)
		if err != nil || result["status"] != "approved" {
			t.Fatalf("approve: %v %v", result, err)
		}
		var superseded sql.NullInt64
		if err := longTerm.DB.QueryRow("SELECT superseded_by FROM long_term_memories WHERE id = ?", source).Scan(&superseded); err != nil {
			t.Fatalf("source: %v", err)
		}
		if !superseded.Valid {
			t.Fatal("source not superseded")
		}
	})
}

func TestLongTermStatsDetailedPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	if _, err := longTerm.SaveText("s", "事实一", "fact", 0.6, nil); err != nil {
		t.Fatalf("save fact: %v", err)
	}
	if _, err := longTerm.SaveText("s", "偏好一", "preference", 0.7, nil); err != nil {
		t.Fatalf("save preference: %v", err)
	}
	if _, err := longTerm.AddPending("待确认一", "user", "", "", "fact", 0.8, "curator", nil); err != nil {
		t.Fatalf("add pending: %v", err)
	}
	stats, err := longTerm.StatsDetailed()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["total"].(int) != 2 {
		t.Fatalf("total %+v", stats)
	}
	byCategory := stats["by_category"].(map[string]int)
	if byCategory["fact"] != 1 || byCategory["preference"] != 1 {
		t.Fatalf("by_category %+v", byCategory)
	}
	if stats["never_accessed"].(int) != 2 || stats["pending"].(int) != 1 {
		t.Fatalf("counts %+v", stats)
	}
}

func TestLongTermSearchCategoryLimitAndSupersedePort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	first, _ := longTerm.SaveText("s", "用户喜欢周杰伦", "preference", 0.9, nil)
	if _, err := longTerm.SaveText("s", "项目使用 Go 重写", "fact", 0.5, nil); err != nil {
		t.Fatalf("save fact: %v", err)
	}
	if _, err := longTerm.SaveText("s", "用户喜欢莫文蔚", "preference", 0.4, nil); err != nil {
		t.Fatalf("save second preference: %v", err)
	}
	if _, err := longTerm.SaveText("s", "用户喜欢王菲", "preference", 0.4, nil); err != nil {
		t.Fatalf("save third preference: %v", err)
	}

	results, err := longTerm.SearchText("周杰伦", "preference", 5, 0.2)
	if err != nil || len(results) != 1 || results[0]["content"] != "用户喜欢周杰伦" {
		t.Fatalf("category search: %v %v", results, err)
	}
	results, err = longTerm.SearchText("周杰伦", "fact", 5, 0.2)
	if err != nil || len(results) != 0 {
		t.Fatalf("fact filter: %v %v", results, err)
	}
	results, err = longTerm.SearchText("用户喜欢", "", 2, 0.2)
	if err != nil || len(results) != 2 {
		t.Fatalf("limit: %v %v", results, err)
	}
	second, _ := longTerm.SaveText("s", "用户喜欢周杰伦的旧结论", "preference", 0.4, nil)
	if err := longTerm.MarkSuperseded(first, second); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	results, err = longTerm.SearchText("用户喜欢周杰伦", "preference", 5, 0.2)
	for _, row := range results {
		if row["id"].(int64) == first {
			t.Fatalf("superseded row returned: %+v", results)
		}
	}
	if err != nil {
		t.Fatalf("superseded search: %v", err)
	}
}

func TestLongTermConcurrentWritesAndSearchPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	var writers sync.WaitGroup
	errs := make(chan error, 4)
	for worker := range 4 {
		writers.Add(1)
		go func(worker int) {
			defer writers.Done()
			for index := range 10 {
				if _, err := longTerm.SaveText("conc_s", "并发事实 "+itoa(worker)+"-"+itoa(index), "fact", 0.8, nil); err != nil {
					errs <- err
					return
				}
			}
		}(worker)
	}
	stop := make(chan struct{})
	readerErr := make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			rows, err := longTerm.ListRecent(10)
			if err != nil {
				readerErr <- err
				return
			}
			for _, row := range rows {
				if text, _ := row["content"].(string); text == "" {
					readerErr <- os.ErrInvalid
					return
				}
			}
		}
	}()
	writers.Wait()
	close(stop)
	select {
	case err := <-errs:
		t.Fatalf("concurrent write: %v", err)
	default:
	}
	select {
	case err := <-readerErr:
		t.Fatalf("concurrent read: %v", err)
	default:
	}
	stats := longTerm.Stats()
	if stats["total"].(int) != 40 {
		t.Fatalf("concurrent rows %+v", stats)
	}
}

func TestManagerInitSessionAndNewMemoriesPort(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	settings := config.Default()
	manager := NewManager(&settings, "s", "", NewShortTerm(50, 0, ""), longTerm, nil)
	if manager.InitSession("测试") != "" {
		t.Fatalf("empty LTM should produce empty context")
	}
	if manager.HasNewMemories() {
		t.Fatalf("new manager should report no new memories")
	}
	if _, err := longTerm.SaveText("s", "测试偏好 喜欢Python", "preference", 0.9, nil); err != nil {
		t.Fatalf("save: %v", err)
	}
	if !manager.HasNewMemories() {
		t.Fatalf("writes should mark new memories")
	}
	if _, err := longTerm.SaveText("s", "测试环境 使用VSCode", "fact", 0.6, nil); err != nil {
		t.Fatalf("save: %v", err)
	}
	context := manager.InitSession("测试")
	if !strings.Contains(context, "相关历史记忆") || !strings.Contains(context, "喜欢Python") || !strings.Contains(context, "使用VSCode") || !strings.Contains(context, "★") {
		t.Fatalf("context %q", context)
	}
	withoutLTM := NewManager(&settings, "s", "", NewShortTerm(50, 0, ""), nil, nil)
	if withoutLTM.InitSession("测试") != "" {
		t.Fatalf("missing LTM should produce empty context")
	}
}

func TestManagerAppendAndTokenGrowthPort(t *testing.T) {
	settings := config.Default()
	settings.OffloadEnabled = false
	manager := NewManager(&settings, "s", "", NewShortTerm(50, 0, ""), nil, nil)
	before := manager.EstimateSTMTokens()
	manager.Append("user", "这是一段比较长的中文内容用来测试token增长", nil)
	manager.Append("assistant", "world", nil)
	if manager.EstimateSTMTokens() <= before {
		t.Fatalf("token count did not grow: %d", manager.EstimateSTMTokens())
	}
	entries := manager.ShortTerm.All()
	if len(entries) != 2 || entries[0].Role != "user" || entries[1].Role != "assistant" {
		t.Fatalf("entries %+v", entries)
	}
}

func TestManagerOffloadLargeToolResultPort(t *testing.T) {
	root := t.TempDir()
	settings := config.Default()
	settings.ChromaPersistDir = filepath.Join(root, "a", "b", "chroma")
	settings.OffloadEnabled = true
	settings.LargeResultThreshold = 1024
	manager := NewManager(&settings, "sess-42", "", NewShortTerm(50, 0, ""), nil, nil)

	content := "[file_read] " + strings.Repeat("x", 2000)
	manager.Append("tool", content, nil)
	stored := manager.ShortTerm.All()[0].Content
	if !strings.HasPrefix(stored, "[file_read] [工具结果已缓存]") || !strings.Contains(stored, "预览(前500字符)") {
		t.Fatalf("stored %q", stored)
	}
	if !strings.Contains(stored, strings.Repeat("x", 500)) || strings.Contains(stored, strings.Repeat("x", 501)) {
		t.Fatalf("preview not truncated to 500")
	}
	files, err := filepath.Glob(filepath.Join(root, "a", "b", "offload", "*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatalf("offload files %v: %v", files, err)
	}
	if !strings.Contains(filepath.Base(files[0]), "sess-42") {
		t.Fatalf("filename %q", files[0])
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || string(raw) != content {
		t.Fatalf("offload content mismatch: %v", err)
	}

	manager.Append("user", content, nil)
	if manager.ShortTerm.All()[1].Content != content {
		t.Fatalf("user content must not be offloaded")
	}
}

func TestShortTermSnipPort(t *testing.T) {
	t.Run("removes oldest messages", func(t *testing.T) {
		shortTerm := NewShortTerm(100, 0, "")
		for index := range 20 {
			shortTerm.Append("user", "msg"+itoa(index), nil)
		}
		if removed := shortTerm.Snip(5); removed != 15 {
			t.Fatalf("removed %d", removed)
		}
		entries := shortTerm.All()
		if len(entries) != 6 || entries[0].Role != "system" || !strings.Contains(entries[0].Content, "上下文已裁剪") {
			t.Fatalf("entries %+v", entries)
		}
	})
	t.Run("under threshold returns zero", func(t *testing.T) {
		shortTerm := NewShortTerm(100, 0, "")
		for index := range 10 {
			shortTerm.Append("user", "msg"+itoa(index), nil)
		}
		if removed := shortTerm.Snip(10); removed != 0 {
			t.Fatalf("removed %d", removed)
		}
	})
}

func TestShortTermCompactIndexedPort(t *testing.T) {
	t.Run("entries replace raw middle tail kept", func(t *testing.T) {
		shortTerm := NewShortTerm(100, 0, "")
		for index := range 20 {
			role := "user"
			if index%2 == 1 {
				role = "assistant"
			}
			shortTerm.Append(role, "msg"+itoa(index), nil)
		}
		shortTerm.CompactIndexed([][3]any{{0, 8, "段1摘要"}, {8, 14, "段2摘要"}}, 6)
		entries := shortTerm.All()
		if len(entries) != 8 {
			t.Fatalf("entries %d", len(entries))
		}
		if !strings.Contains(entries[0].Content, "段1摘要") || entries[0].Metadata["memory_index"] != true || entries[0].Metadata["seg_start"] != 0 {
			t.Fatalf("first index %+v", entries[0])
		}
		last := entries[len(entries)-1]
		if last.Content != "msg19" || last.Role != "assistant" {
			t.Fatalf("last %+v", last)
		}
		joined := strings.Join(func() []string {
			values := make([]string, len(entries))
			for index, entry := range entries {
				values[index] = entry.Content
			}
			return values
		}(), "\n")
		if strings.Contains(joined, "msg3") {
			t.Fatalf("middle raw message retained: %q", joined)
		}
	})

	t.Run("second compaction preserves old entries", func(t *testing.T) {
		shortTerm := NewShortTerm(100, 0, "")
		for index := range 20 {
			shortTerm.Append("user", "msg"+itoa(index), nil)
		}
		shortTerm.CompactIndexed([][3]any{{0, 14, "第一轮摘要"}}, 6)
		first := shortTerm.All()[0]
		for index := range 10 {
			shortTerm.Append("user", "new"+itoa(index), nil)
		}
		shortTerm.CompactIndexed([][3]any{{14, 26, "第二轮摘要"}}, 6)
		entries := shortTerm.All()
		if entries[0].Content != first.Content || entries[0].Metadata["seg_end"] != first.Metadata["seg_end"] {
			t.Fatalf("old index changed: %+v vs %+v", entries[0], first)
		}
		indexed := 0
		secondSeen := false
		for _, entry := range entries {
			if entry.Metadata != nil && entry.Metadata["memory_index"] == true {
				indexed++
			}
			if strings.Contains(entry.Content, "第二轮摘要") {
				secondSeen = true
			}
		}
		if indexed != 2 || !secondSeen {
			t.Fatalf("entries %+v", entries)
		}
	})
}

func indexedShortTerm(sizes []int) *ShortTerm {
	shortTerm := NewShortTerm(100, 0, "")
	for index, size := range sizes {
		shortTerm.Append("system", "[历史索引 消息"+itoa(index*10+1)+"-"+itoa(index*10+10)+"] "+strings.Repeat("摘", size),
			map[string]any{"memory_index": true, "seg_start": index * 10, "seg_end": index*10 + 10})
	}
	shortTerm.Append("user", "最近的问题", nil)
	return shortTerm
}

func TestShortTermFoldIndexPort(t *testing.T) {
	t.Run("under budget noop", func(t *testing.T) {
		shortTerm := indexedShortTerm([]int{10, 10})
		if folded := shortTerm.FoldIndex(100000); folded != 0 {
			t.Fatalf("folded %d", folded)
		}
		if len(shortTerm.All()) != 3 {
			t.Fatalf("entries %d", len(shortTerm.All()))
		}
	})
	t.Run("folds oldest keeps newest", func(t *testing.T) {
		shortTerm := indexedShortTerm([]int{200, 200, 10})
		if folded := shortTerm.FoldIndex(60); folded != 2 {
			t.Fatalf("folded %d", folded)
		}
		entries := shortTerm.All()
		directories := 0
		for _, entry := range entries {
			if entry.Metadata != nil && entry.Metadata["archive_dir"] == true {
				directories++
				if !strings.Contains(entry.Content, "消息1-20") || !strings.Contains(entry.Content, "history_search") {
					t.Fatalf("directory %q", entry.Content)
				}
			}
		}
		if directories != 1 {
			t.Fatalf("directories %d", directories)
		}
		if entries[len(entries)-1].Content != "最近的问题" {
			t.Fatalf("last %q", entries[len(entries)-1].Content)
		}
	})
	t.Run("directory not refolded", func(t *testing.T) {
		shortTerm := indexedShortTerm([]int{200, 200, 10})
		shortTerm.FoldIndex(60)
		shortTerm.Append("system", "[历史索引 消息31-40] "+strings.Repeat("新", 200),
			map[string]any{"memory_index": true, "seg_start": 30, "seg_end": 40})
		shortTerm.FoldIndex(60)
		directories := 0
		for _, entry := range shortTerm.All() {
			if entry.Metadata != nil && entry.Metadata["archive_dir"] == true {
				directories++
			}
		}
		if directories != 1 {
			t.Fatalf("directories %d", directories)
		}
	})
	t.Run("all folded when budget tiny", func(t *testing.T) {
		shortTerm := indexedShortTerm([]int{200, 200})
		shortTerm.FoldIndex(1)
		entries := shortTerm.All()
		directories := 0
		for _, entry := range entries {
			if entry.Metadata != nil && entry.Metadata["archive_dir"] == true {
				directories++
				if !strings.Contains(entry.Content, "消息1-20") {
					t.Fatalf("directory %q", entry.Content)
				}
			}
		}
		if directories != 1 || entries[len(entries)-1].Content != "最近的问题" {
			t.Fatalf("entries %+v", entries)
		}
	})
}

func TestShortTermJSONPort(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		shortTerm := NewShortTerm(50, 0, "")
		var decoded struct {
			Messages []Entry `json:"messages"`
			Summary  string  `json:"summary"`
		}
		if err := json.Unmarshal([]byte(shortTerm.ToJSON()), &decoded); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(decoded.Messages) != 0 || decoded.Summary != "" {
			t.Fatalf("decoded %+v", decoded)
		}
	})
	t.Run("roundtrip", func(t *testing.T) {
		shortTerm := NewShortTerm(50, 0, "")
		shortTerm.Append("user", "问题1", nil)
		shortTerm.Append("assistant", "回答1", nil)
		shortTerm.Compact("摘要", 2)
		restored, err := ShortTermFromJSON(shortTerm.ToJSON(), 10, 0)
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		entries := restored.All()
		if len(entries) != 3 || entries[1].Content != "问题1" || restored.Summary() != "摘要" {
			t.Fatalf("restored %+v summary %q", entries, restored.Summary())
		}
	})
	t.Run("empty messages is an empty array", func(t *testing.T) {
		shortTerm := NewShortTerm(10, 0, "")
		if !strings.Contains(shortTerm.ToJSON(), `"messages":[]`) {
			t.Fatalf("empty json = %s", shortTerm.ToJSON())
		}
	})
	t.Run("max messages from source", func(t *testing.T) {
		shortTerm := NewShortTerm(3, 0, "")
		for index := range 4 {
			shortTerm.Append("user", string(rune('a'+index)), nil)
		}
		restored, err := ShortTermFromJSON(shortTerm.ToJSON(), 10, 0)
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		if len(restored.All()) != 3 {
			t.Fatalf("entries %d", len(restored.All()))
		}
	})
}

func TestMissingMemoryPrimitivesPort(t *testing.T) {
	t.Run("projection", func(t *testing.T) {
		messages := []map[string]any{
			{"role": "assistant", "content": strings.Repeat("x", 1500)},
			{"role": "user", "content": "keep"},
			{"role": "user", "content": "recent 1"},
			{"role": "user", "content": "recent 2"},
			{"role": "user", "content": "recent 3"},
			{"role": "user", "content": "recent 4"},
		}
		projected := ProjectMild(messages, nil)
		if len(projected) != 6 || !strings.Contains(projected[0]["content"].(string), "投影截断") {
			t.Fatalf("projection = %v", projected)
		}
	})
	t.Run("microcompact and compaction engine", func(t *testing.T) {
		settings := config.Default()
		shortTerm := NewShortTerm(50, 0, "")
		manager := NewManager(&settings, "engine", "", shortTerm, nil, &testCompleter{response: "summary"})
		for index := 0; index < 7; index++ {
			shortTerm.Append("tool", "Action: read[/x]", nil)
		}
		manager.Microcompact()
		if !strings.Contains(shortTerm.All()[0].Content, "微压缩") {
			t.Fatalf("microcompact = %q", shortTerm.All()[0].Content)
		}
		result := SegmentSummarize(shortTerm.All(), &testCompleter{response: "summary"}, 1, 2, "")
		if result == nil || len(result.Entries) == 0 {
			t.Fatalf("segment summarize = %+v", result)
		}
	})
	t.Run("circuit breaker", func(t *testing.T) {
		breaker := NewCircuitBreaker(1, 10)
		breaker.RecordFailure()
		if !breaker.IsOpen() || breaker.ShouldAllow() {
			t.Fatalf("breaker = %s", breaker.State())
		}
		breaker.Reset()
		if !breaker.ShouldAllow() {
			t.Fatal("reset breaker rejected")
		}
	})

}

func TestAddPendingDeduplicatesAndApproveSupersedesSources(t *testing.T) {
	_, longTerm := openPortLongTerm(t)
	sources := []int64{}
	for _, content := range []string{"source one", "source two"} {
		id, err := longTerm.SaveText("s", content, "note", 0.8, nil)
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		sources = append(sources, id)
	}
	first, err := longTerm.AddPending("condensed preference", "user", "", "memo", "preference", 0.9, "curator", sources)
	if err != nil || first == 0 {
		t.Fatalf("add pending: %v %v", first, err)
	}
	duplicate, err := longTerm.AddPending("condensed preference", "user", "", "memo", "preference", 0.9, "curator", sources)
	if err != nil || duplicate != 0 {
		t.Fatalf("duplicate pending: %v %v", duplicate, err)
	}
	result, err := longTerm.ApprovePending(first)
	if err != nil || result["status"] != "approved" || result["memory_id"] == nil {
		t.Fatalf("approve: %v %v", result, err)
	}
	for _, source := range sources {
		var superseded sql.NullInt64
		if err := longTerm.DB.QueryRow("SELECT superseded_by FROM long_term_memories WHERE id = ?", source).Scan(&superseded); err != nil {
			t.Fatalf("source state: %v", err)
		}
		if !superseded.Valid {
			t.Fatalf("source %d was not superseded", source)
		}
	}
}
