package memory

import (
	"os"
	"path/filepath"
	"testing"

	"agentnexus/internal/config"
	"agentnexus/internal/store"
)

func TestShortTermWALAndCompaction(t *testing.T) {
	dir := t.TempDir()
	wal := filepath.Join(dir, "stm.wal")
	shortTerm := NewShortTerm(3, 0, wal)
	for i := 0; i < 5; i++ {
		shortTerm.Append("user", "message-"+itoa(i), nil)
	}
	if len(shortTerm.All()) != 3 {
		t.Fatalf("max messages not enforced: %d", len(shortTerm.All()))
	}
	if _, err := os.Stat(wal); err != nil {
		t.Fatalf("wal not flushed: %v", err)
	}
	recovered := NewShortTerm(3, 0, wal)
	if len(recovered.All()) != 3 {
		t.Fatalf("wal recovery failed: %d", len(recovered.All()))
	}
	if _, err := os.Stat(wal); !os.IsNotExist(err) {
		t.Fatalf("wal not removed after recovery")
	}
	recovered.CompactFull("summary text", true, 1)
	if recovered.Summary() != "summary text" {
		t.Fatalf("summary %q", recovered.Summary())
	}
	entries := recovered.All()
	if len(entries) != 2 || entries[0].Role != "system" {
		t.Fatalf("compact layout %+v", entries)
	}
}

func TestLongTermSaveSearchAndDedup(t *testing.T) {
	dir := t.TempDir()
	memoryStore, err := store.OpenMemory(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer memoryStore.Close()
	longTerm, err := NewLongTerm(memoryStore.DB, 100, 90, nil)
	if err != nil {
		t.Fatalf("ltm: %v", err)
	}
	first, err := longTerm.SaveText("session", "用户喜欢周杰伦的音乐", "preference", 0.9, nil)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	second, err := longTerm.SaveText("session", "用户喜欢周杰伦的音乐", "preference", 0.5, nil)
	if err != nil {
		t.Fatalf("dedup: %v", err)
	}
	if first != second {
		t.Fatalf("duplicate created new row %d vs %d", first, second)
	}
	results, err := longTerm.SearchText("周杰伦", "", 5, 0.2)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0]["content"] != "用户喜欢周杰伦的音乐" {
		t.Fatalf("search results %+v", results)
	}
	if score, ok := results[0]["_score"].(float64); !ok || score <= 0 {
		t.Fatalf("missing score %+v", results[0])
	}
	stats := longTerm.Stats()
	if stats["total"].(int) != 1 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestProjectMemory(t *testing.T) {
	workspace := t.TempDir()
	project, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if _, err := project.AddEntry("memo", "build with go test ./...", "go build"); err != nil {
		t.Fatalf("add: %v", err)
	}
	project.UpdateState("rewriting backend")
	context := project.FormatContext()
	if context == "" || !contains(context, "build with go test") || !contains(context, "rewriting backend") {
		t.Fatalf("context %q", context)
	}
	project.LogWork("completed turn", "details")
	entries, err := os.ReadDir(filepath.Join(project.Root, "worklog"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("worklog missing: %v", err)
	}
}

func TestManagerRulesAndExtraction(t *testing.T) {
	dir := t.TempDir()
	memoryStore, err := store.OpenMemory(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer memoryStore.Close()
	longTerm, _ := NewLongTerm(memoryStore.DB, 100, 90, nil)
	settings := config.Default()
	fake := &fakeCompleter{response: `{"fact": ["用户喜欢周杰伦"], "preference": [], "note": []}`}
	manager := NewManager(&settings, "session", t.TempDir(), NewShortTerm(50, 0, ""), longTerm, fake)
	if manager.shouldExtractRules("怎么编译", "运行 go build") != "no" {
		t.Fatalf("skip rule failed")
	}
	if manager.shouldExtractRules("记住我喜欢周杰伦", "好的") != "yes" {
		t.Fatalf("strong signal rule failed")
	}
	manager.runExtraction("记住我喜欢周杰伦", "好的")
	results, err := longTerm.ListRecent(10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(results) != 1 || results[0]["category"] != "fact" {
		t.Fatalf("extraction results %+v", results)
	}
}

type fakeCompleter struct {
	response string
}

func (f *fakeCompleter) Complete(string) (string, error) {
	return f.response, nil
}

func contains(text, needle string) bool {
	return len(text) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(text); i++ {
			if text[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

func TestRecentNotesAndPending(t *testing.T) {
	dir := t.TempDir()
	memoryStore, err := store.OpenMemory(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer memoryStore.Close()
	longTerm, err := NewLongTerm(memoryStore.DB, 100, 90, nil)
	if err != nil {
		t.Fatalf("ltm: %v", err)
	}
	if _, err := longTerm.SaveText("s1", "项目使用 Go 重写后端", "note", 0.6, nil); err != nil {
		t.Fatalf("save note: %v", err)
	}
	if _, err := longTerm.SaveText("s1", "用户偏好简洁输出", "fact", 0.8, nil); err != nil {
		t.Fatalf("save fact: %v", err)
	}
	notes, err := longTerm.RecentNoteMemories(7, 50)
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes: %v %v", notes, err)
	}
	id, err := longTerm.AddPending("用户长期偏好简洁输出", "user", "", "memo", "preference", 0.8, "curator", []int64{1})
	if err != nil || id == 0 {
		t.Fatalf("add pending: %v %v", id, err)
	}
	pending, err := longTerm.GetPending(id)
	if err != nil || pending["content"] != "用户长期偏好简洁输出" {
		t.Fatalf("pending: %v %v", pending, err)
	}
}

func TestCollaborationMessagesPersist(t *testing.T) {
	dir := t.TempDir()
	memoryStore, err := store.OpenMemory(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer memoryStore.Close()
	if _, err := memoryStore.RecordCollaborationMessage("s1", "run1", "sub1", "report", "progress", 0); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := memoryStore.RecordCollaborationMessage("s1", "run1", "sub1", "question", "which file?", 1); err != nil {
		t.Fatalf("record question: %v", err)
	}
	messages, err := memoryStore.ListCollaborationMessages("s1", "sub1", 0, 10)
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages: %v %v", messages, err)
	}
	if messages[1]["content"] != "which file?" {
		t.Fatalf("content: %v", messages[1])
	}
}
