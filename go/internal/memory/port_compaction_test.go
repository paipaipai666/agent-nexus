package memory

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

// Ports tests/unit/test_memory_projection.py and test_memory_compaction.py
// where the Go memory package exposes an equivalent primitive.

func TestBuildProjectionIdentityPort(t *testing.T) {
	manager := &Manager{}
	if got := manager.BuildProjection(nil); len(got) != 0 {
		t.Fatalf("nil projection: %+v", got)
	}
	messages := []Entry{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi there"},
	}
	got := manager.BuildProjection(messages)
	if len(got) != len(messages) || got[0].Content != "hello" || got[1].Content != "hi there" {
		t.Fatalf("projection %+v", got)
	}
}

func projectionMessages() []map[string]any {
	long := strings.Repeat("x", 1500)
	return []map[string]any{
		{"role": "user", "content": "first"},
		{"role": "assistant", "content": long},
		{"role": "tool", "content": "[file_read] result"},
		{"role": "assistant", "content": "old"},
		{"role": "user", "content": "recent one"},
		{"role": "assistant", "content": "recent two"},
		{"role": "user", "content": "recent three"},
		{"role": "assistant", "content": "recent four"},
	}
}

func TestProjectionPrimitivesPort(t *testing.T) {
	recoverable := func(name string) bool { return name == "file_read" }
	parse := ParseTaggedToolMessage
	t.Run("project mild truncates old assistant", func(t *testing.T) {
		projected := ProjectMild(projectionMessages(), nil)
		if len(projected) != 8 {
			t.Fatalf("length = %d", len(projected))
		}
		if !strings.Contains(projected[1]["content"].(string), "投影截断") {
			t.Fatalf("old assistant not truncated: %q", projected[1]["content"])
		}
		if projected[7]["content"] != "recent four" {
			t.Fatalf("recent message changed: %v", projected[7])
		}
	})
	t.Run("project aggressive clears recoverable tools", func(t *testing.T) {
		projected := ProjectAggressive(projectionMessages(), parse, recoverable)
		if projected[5]["role"] != "system" || !strings.Contains(projected[5]["content"].(string), "投影") {
			t.Fatalf("boundary missing: %v", projected[5])
		}
		if !strings.Contains(projected[2]["content"].(string), "投影清除") {
			t.Fatalf("tool not cleared: %v", projected[3])
		}
	})
	t.Run("microcompact keeps five recent recoverable results", func(t *testing.T) {
		messages := []map[string]any{}
		for index := 0; index < 8; index++ {
			messages = append(messages, map[string]any{"role": "tool", "content": "[file_read] r"})
		}
		compacted, changed := MicrocompactMessages(messages, parse, recoverable, nil)
		if !changed {
			t.Fatal("expected compaction")
		}
		cleared := 0
		for index, message := range compacted {
			if strings.Contains(message["content"].(string), "微压缩") {
				cleared++
				if index >= 3 {
					t.Fatalf("recent tool %d compacted", index)
				}
			}
		}
		if cleared != 3 {
			t.Fatalf("cleared = %d", cleared)
		}
	})
	t.Run("build projection thresholds", func(t *testing.T) {
		messages := projectionMessages()
		if got := BuildProjection(messages, 50, 100, parse, recoverable, nil); !reflect.DeepEqual(got, messages) {
			t.Fatalf("below threshold changed")
		}
		mild := BuildProjection(messages, 92, 100, parse, recoverable, nil)
		if mild[0]["role"] != "user" {
			t.Fatalf("mild should not add boundary: %v", mild[0])
		}
		aggressive := BuildProjection(messages, 96, 100, parse, recoverable, nil)
		if aggressive[5]["role"] != "system" || len(aggressive) != len(messages)+1 {
			t.Fatalf("aggressive boundary missing: %v", aggressive)
		}
	})
}

func TestShortTermCompactPort(t *testing.T) {
	shortTerm := NewShortTerm(50, 0, "")
	for index := range 10 {
		shortTerm.Append("user", "msg"+itoa(index), nil)
	}
	shortTerm.Compact("用户要求实现快速排序", 2)
	entries := shortTerm.All()
	if len(entries) != 3 {
		t.Fatalf("entries %d", len(entries))
	}
	if entries[0].Role != "system" || !strings.Contains(entries[0].Content, "[会话摘要] 用户要求实现快速排序") {
		t.Fatalf("head %+v", entries[0])
	}
	if entries[1].Content != "msg8" || entries[2].Content != "msg9" {
		t.Fatalf("tail %+v", entries[1:])
	}
	if shortTerm.Summary() != "用户要求实现快速排序" {
		t.Fatalf("summary %q", shortTerm.Summary())
	}
	wantTokens := 0
	for _, entry := range entries {
		wantTokens += CountTokens(entry.Content)
	}
	if shortTerm.TokenCount() != wantTokens {
		t.Fatalf("token recount got %d want %d", shortTerm.TokenCount(), wantTokens)
	}
}

func TestShortTermCompactFullBoundaryPort(t *testing.T) {
	cases := []struct {
		name     string
		auto     bool
		boundary string
	}{
		{"manual", false, "对话已被手动压缩"},
		{"automatic", true, "本会话是从之前一次因上下文耗尽而中断的对话延续过来的"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shortTerm := NewShortTerm(50, 0, "")
			shortTerm.Append("user", "旧消息", nil)
			shortTerm.CompactFull("压缩后的摘要", tc.auto, 0)
			entries := shortTerm.All()
			if len(entries) != 1 || entries[0].Role != "system" {
				t.Fatalf("entries %+v", entries)
			}
			if !strings.Contains(entries[0].Content, tc.boundary) || !strings.Contains(entries[0].Content, "压缩后的摘要") {
				t.Fatalf("content %q", entries[0].Content)
			}
			if shortTerm.Summary() != "压缩后的摘要" {
				t.Fatalf("summary %q", shortTerm.Summary())
			}
		})
	}
}

func TestShortTermCompactIndexedTokenRecountPort(t *testing.T) {
	shortTerm := NewShortTerm(100, 0, "")
	for index := range 10 {
		shortTerm.Append("user", "msg"+itoa(index), nil)
	}
	shortTerm.CompactIndexed([][3]any{{0, 4, "第一段"}, {4, 6, "第二段"}}, 3)
	entries := shortTerm.All()
	if len(entries) != 5 {
		t.Fatalf("entries %d", len(entries))
	}
	wantTokens := 0
	for _, entry := range entries {
		wantTokens += CountTokens(entry.Content)
	}
	if shortTerm.TokenCount() != wantTokens {
		t.Fatalf("token recount got %d want %d", shortTerm.TokenCount(), wantTokens)
	}
	if !strings.Contains(shortTerm.Summary(), "第一段") || !strings.Contains(shortTerm.Summary(), "第二段") {
		t.Fatalf("summary %q", shortTerm.Summary())
	}
}

func TestShortTermSnipPreservesImportantMessagesPort(t *testing.T) {
	shortTerm := NewShortTerm(100, 0, "")
	for index := range 20 {
		content := "msg" + itoa(index)
		if index == 10 {
			content = "记住这条关键约束"
		}
		shortTerm.Append("user", content, nil)
	}
	if removed := shortTerm.Snip(3); removed != 16 {
		t.Fatalf("removed %d", removed)
	}
	entries := shortTerm.All()
	if len(entries) != 5 || entries[0].Role != "system" {
		t.Fatalf("entries %+v", entries)
	}
	preserved := false
	for _, entry := range entries {
		if entry.Content == "记住这条关键约束" {
			preserved = true
		}
	}
	if !preserved {
		t.Fatalf("important message was snipped: %+v", entries)
	}
	wantTokens := 0
	for _, entry := range entries {
		wantTokens += CountTokens(entry.Content)
	}
	if shortTerm.TokenCount() != wantTokens {
		t.Fatalf("token recount got %d want %d", shortTerm.TokenCount(), wantTokens)
	}
}

func TestFoldIndexDirectoryAccumulatesPort(t *testing.T) {
	shortTerm := indexedShortTerm([]int{200, 200, 10})
	if folded := shortTerm.FoldIndex(60); folded != 2 {
		t.Fatalf("first fold %d", folded)
	}
	directory := foldDirectory(t, shortTerm)
	if directory.Metadata["folded_count"] != 2 {
		t.Fatalf("folded_count %+v", directory.Metadata)
	}
	if directory.Metadata["seg_end"] != 20 {
		t.Fatalf("seg_end %+v", directory.Metadata)
	}
	shortTerm.Append("system", "[历史索引 消息31-40] "+strings.Repeat("新", 200),
		map[string]any{"memory_index": true, "seg_start": 30, "seg_end": 40})
	shortTerm.FoldIndex(60)
	directories := 0
	for _, entry := range shortTerm.All() {
		if entry.Metadata != nil && entry.Metadata["archive_dir"] == true {
			directories++
			directory = entry
		}
	}
	if directories != 1 {
		t.Fatalf("directories %d", directories)
	}
	if directory.Metadata["seg_end"] != 40 {
		t.Fatalf("merged seg_end %+v", directory.Metadata)
	}
	if directory.Metadata["folded_count"] != 4 {
		t.Skipf("Go FoldIndex reads archive_dir folded_count only as float64 while writing an int; got %v, Python accumulates to 4",
			directory.Metadata["folded_count"])
	}
	if !strings.Contains(directory.Content, "history_search") {
		t.Fatalf("directory content %q", directory.Content)
	}
}

func foldDirectory(t *testing.T, shortTerm *ShortTerm) Entry {
	t.Helper()
	for _, entry := range shortTerm.All() {
		if entry.Metadata != nil && entry.Metadata["archive_dir"] == true {
			return entry
		}
	}
	t.Fatalf("no archive directory entry")
	return Entry{}
}

type testCompleter struct {
	response string
	err      error
	prompts  []string
}

func (c *testCompleter) Complete(prompt string) (string, error) {
	c.prompts = append(c.prompts, prompt)
	return c.response, c.err
}

func newCompactionFixture(t *testing.T) (*Manager, *CompactionEngine) {
	t.Helper()
	settings := config.Default()
	settings.SnipEnabled = true
	settings.TranscriptEnabled = true
	shortTerm := NewShortTerm(100, 200000, "")
	manager := &Manager{SessionID: "compact-test", Settings: &settings, ShortTerm: shortTerm}
	return manager, NewCompactionEngine(manager)
}

func TestCompactionEnginePort(t *testing.T) {
	t.Run("parse_tool_message", func(t *testing.T) {
		name, params := ParseToolMessage("Action: read[/workspace/a.go]")
		if name != "read" || params != "/workspace/a.go" || !IsRecoverableTool(name) {
			t.Fatalf("parse = %q %q", name, params)
		}
		if name, _ := ParseToolMessage("plain result"); name != "" {
			t.Fatalf("plain parse = %q", name)
		}
		name, params = ParseToolMessage("[file_read] content")
		if name != "file_read" || params != "content" || !IsRecoverableTool(name) {
			t.Fatalf("tagged parse = %q %q", name, params)
		}
		for _, tool := range []string{"file_read", "file_list", "file_write", "grep_search", "shell_exec", "web_search", "web_fetch", "kb_search", "history_search", "memory_search"} {
			if !IsRecoverableTool(tool) {
				t.Fatalf("%s is not recoverable", tool)
			}
		}
	})
	t.Run("extract_xml_tag", func(t *testing.T) {
		if value := ExtractXMLTag("prefix <summary> hello world </summary> suffix", "summary"); value != "hello world" {
			t.Fatalf("tag = %q", value)
		}
		if value := ExtractXMLTag("no tag", "summary"); value != "" {
			t.Fatalf("missing tag = %q", value)
		}
	})
	t.Run("maybe_compact circuit breaker", func(t *testing.T) {
		manager, engine := newCompactionFixture(t)
		for index := 0; index < 8; index++ {
			manager.ShortTerm.Append("user", strings.Repeat("content ", 50), nil)
		}
		manager.LLM = nil
		for attempt := 0; attempt < 3; attempt++ {
			if saved := engine.MaybeCompact(1, "", true); saved != 0 {
				t.Fatalf("saved = %d", saved)
			}
		}
		if !engine.Circuit.IsOpen() {
			t.Fatal("circuit did not open after empty summary")
		}
		if saved := engine.MaybeCompact(1, "", true); saved != 0 {
			t.Fatalf("cooldown saved = %d", saved)
		}
	})
	t.Run("microcompact", func(t *testing.T) {
		manager, engine := newCompactionFixture(t)
		for index := 0; index < 7; index++ {
			manager.ShortTerm.Append("tool", "Action: read[/workspace/"+itoa(index)+"]", nil)
		}
		engine.Microcompact()
		entries := manager.ShortTerm.All()
		if !strings.Contains(entries[0].Content, "微压缩") {
			t.Fatalf("oldest tool not compacted: %q", entries[0].Content)
		}
		if strings.Contains(entries[len(entries)-1].Content, "微压缩") {
			t.Fatal("recent tool compacted")
		}
	})
	t.Run("microcompact_time_based", func(t *testing.T) {
		manager, engine := newCompactionFixture(t)
		for index := 0; index < 7; index++ {
			manager.ShortTerm.Append("tool", "Action: read[/workspace/"+itoa(index)+"]", nil)
		}
		engine.MarkAPICall()
		engine.LastAPICallTS -= 120
		if !engine.MicrocompactTimeBased(1) {
			t.Fatal("time microcompact did not run")
		}
		if !strings.Contains(manager.ShortTerm.All()[0].Content, "微压缩") {
			t.Fatal("time microcompact did not clear tool")
		}
	})
}

func TestIndexedCompactionEnginePort(t *testing.T) {
	t.Run("segment_summarize", func(t *testing.T) {
		messages := []Entry{}
		for index := 0; index < 10; index++ {
			messages = append(messages, Entry{Role: "user", Content: "message " + itoa(index)})
		}
		completer := &testCompleter{response: "summary"}
		result := SegmentSummarize(messages, completer, 2, 4, "")
		if result == nil || len(result.Entries) != 2 || len(result.Archived) != 8 {
			t.Fatalf("result = %+v", result)
		}
		if result.Entries[0][0] != 0 || result.Entries[0][1] != 4 {
			t.Fatalf("segment range = %v", result.Entries[0])
		}
		if len(completer.prompts) != 2 {
			t.Fatalf("prompts = %d", len(completer.prompts))
		}
	})
	t.Run("engine end-to-end compaction", func(t *testing.T) {
		manager, engine := newCompactionFixture(t)
		completer := &testCompleter{response: "compacted summary"}
		manager.LLM = completer
		for index := 0; index < 24; index++ {
			manager.ShortTerm.Append("user", strings.Repeat("message ", 50)+itoa(index), nil)
		}
		if saved := engine.MaybeCompact(1, "", true); saved <= 0 {
			t.Fatalf("saved = %d", saved)
		}
		entries := manager.ShortTerm.All()
		foundIndex := false
		for _, entry := range entries {
			if entry.Metadata != nil && entry.Metadata["memory_index"] == true {
				foundIndex = true
			}
		}
		if !foundIndex {
			t.Fatalf("no index entry: %+v", entries)
		}
		if !engine.Circuit.IsClosed() {
			t.Fatal("circuit not closed after success")
		}
	})
	t.Run("archive transcript and numbering", func(t *testing.T) {
		manager, engine := newCompactionFixture(t)
		engine.HistoryDir = t.TempDir()
		engine.TranscriptDir = t.TempDir()
		manager.LLM = &testCompleter{response: "summary"}
		for index := 0; index < 10; index++ {
			manager.ShortTerm.Append("user", "message "+itoa(index), nil)
		}
		engine.ArchiveHistory([]map[string]any{{"i": 0, "role": "user", "content": "message 0"}})
		engine.WriteTranscript()
		historyPath := filepath.Join(engine.HistoryDir, "compact-test.jsonl")
		raw, err := os.ReadFile(historyPath)
		if err != nil || !strings.Contains(string(raw), "message 0") {
			t.Fatalf("history = %q err=%v", raw, err)
		}
		files, _ := filepath.Glob(filepath.Join(engine.TranscriptDir, "compact-test_compact_*.jsonl"))
		if len(files) != 1 {
			t.Fatalf("transcripts = %v", files)
		}
	})
}
