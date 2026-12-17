package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentnexus/internal/config"
)

// Ports tests/unit/test_project_memory.py for the Go ProjectMemory CRUD store.
func TestLegacyReflectionCannotReplaceEvidence(t *testing.T) {
	_, l := openPortLongTerm(t)
	id, err := l.Save("a", "keep this evidence", "note", 0.8, nil)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := l.AddPending("legacy reflection", "user", "", "memo", "fact", 0.8, "reflection", []int64{id})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = l.ApprovePending(proposal)
	var count int
	if err := l.DB.QueryRow(`SELECT COUNT(*) FROM long_term_memories WHERE id=? AND superseded_by IS NULL`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy proposal replaced evidence: %v %d", err, count)
	}
}

func TestProjectIndexWithOversizedHeader(t *testing.T) {
	p, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Root, "MEMORY.md")
	if err := os.WriteFile(path, []byte(strings.Repeat("custom header\n", 205)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddEntry("decision", "keep this decision", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.FormatContext(), "keep this decision") {
		t.Fatal("latest decision was dropped")
	}
}

func TestProjectMemoryRejectsInvalidLayout(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, projectDirName)
	if err := os.MkdirAll(filepath.Join(dir, "MEMORY.md"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := NewProjectMemory(workspace); err == nil {
		t.Fatal("accepted a directory as memory index")
	}
}

func TestProjectMemoryLayoutPort(t *testing.T) {
	workspace := t.TempDir()
	project, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	if info, err := os.Stat(project.Root); err != nil || !info.IsDir() {
		t.Fatalf("root missing: %v", err)
	}
	for _, directory := range []string{"worklog", "archive"} {
		if info, err := os.Stat(filepath.Join(project.Root, directory)); err != nil || !info.IsDir() {
			t.Fatalf("%s missing: %v", directory, err)
		}
	}
	for _, name := range []string{"MEMORY.md", "memo.md", "decisions.md", "lessons.md", "state.md", ".gitignore"} {
		if info, err := os.Stat(filepath.Join(project.Root, name)); err != nil || info.IsDir() {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(project.Root, ".gitignore"))
	if err != nil {
		t.Fatalf("gitignore: %v", err)
	}
	gitignore := string(raw)
	for _, marker := range []string{"worklog/", "archive/", "state.md"} {
		if !strings.Contains(gitignore, marker) {
			t.Fatalf("gitignore %q missing %q", gitignore, marker)
		}
	}
	if strings.Contains(gitignore, "memo.md") {
		t.Fatalf("gitignore must not exclude memo.md: %q", gitignore)
	}
}

func TestProjectMemoryLayoutIdempotentPort(t *testing.T) {
	workspace := t.TempDir()
	project, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	if _, err := project.AddEntry("memo", "用 pnpm 而不是 npm", ""); err != nil {
		t.Fatalf("add entry: %v", err)
	}
	reopened, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(reopened.Root, "memo.md"))
	if err != nil || !strings.Contains(string(raw), "pnpm") {
		t.Fatalf("content lost: %q %v", raw, err)
	}
}

func TestProjectMemoryAddEntryPort(t *testing.T) {
	workspace := t.TempDir()
	project, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	added, err := project.AddEntry("decision", "用 SQLite 因为 WAL 并发", "")
	if err != nil || !added {
		t.Fatalf("add decision: %v %v", added, err)
	}
	topic, err := os.ReadFile(filepath.Join(project.Root, "decisions.md"))
	if err != nil || !strings.Contains(string(topic), "用 SQLite 因为 WAL 并发") {
		t.Fatalf("decisions %q: %v", topic, err)
	}
	index, err := os.ReadFile(filepath.Join(project.Root, "MEMORY.md"))
	if err != nil || !strings.Contains(string(index), "- [decision]") || !strings.Contains(string(index), "用 SQLite 因为 WAL 并发") {
		t.Fatalf("index %q: %v", index, err)
	}
}

func TestProjectMemoryDedupPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	first, err := project.AddEntry("memo", "构建命令是 just build", "")
	if err != nil || !first {
		t.Fatalf("first add: %v %v", first, err)
	}
	second, err := project.AddEntry("memo", "构建命令是 just build", "")
	if err != nil || second {
		t.Fatalf("duplicate add: %v %v", second, err)
	}
	raw, _ := os.ReadFile(filepath.Join(project.Root, "memo.md"))
	if count := strings.Count(string(raw), "构建命令是 just build"); count != 1 {
		t.Fatalf("duplicate count %d", count)
	}
}

func TestProjectMemoryInvalidKindPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	if _, err := project.AddEntry("nonsense", "内容", ""); err == nil || !strings.Contains(err.Error(), "unknown entry kind") {
		t.Fatalf("invalid kind error %v", err)
	}
}

func TestProjectMemoryMultilineAndTagsPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	if _, err := project.AddEntry("lesson", "第一行\n第二行", "db migration"); err != nil {
		t.Fatalf("add: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(project.Root, "lessons.md"))
	if err != nil {
		t.Fatalf("lessons: %v", err)
	}
	if !strings.Contains(string(raw), "第一行 第二行 #db #migration") {
		t.Fatalf("lessons %q", raw)
	}
}

func TestProjectMemoryIndexTrimPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	const overflowEntries = maxIndexLines + 5
	for index := range overflowEntries {
		if _, err := project.AddEntry("memo", fmt.Sprintf("entry-%03d", index), ""); err != nil {
			t.Fatalf("add %d: %v", index, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(project.Root, "MEMORY.md"))
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > 200 {
		t.Fatalf("index lines %d", len(lines))
	}
	content := strings.Join(lines, "\n")
	if !strings.Contains(content, "# 项目记忆索引") {
		t.Fatalf("header missing")
	}
	if !strings.Contains(content, "entry-204") {
		t.Fatalf("newest entry missing")
	}
	if strings.Contains(content, "entry-000") {
		t.Fatalf("oldest entry retained")
	}
}

func TestProjectMemoryWorklogPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	project.LogWork("完成任务", "实现登录接口")
	logs, err := filepath.Glob(filepath.Join(project.Root, "worklog", "*.md"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("logs %v: %v", logs, err)
	}
	raw, err := os.ReadFile(logs[0])
	if err != nil || !strings.Contains(string(raw), "完成任务") || !strings.Contains(string(raw), "实现登录接口") {
		t.Fatalf("worklog %q: %v", raw, err)
	}
	project.LogWork("  ", "ignored")
	if after, _ := filepath.Glob(filepath.Join(project.Root, "worklog", "*.md")); len(after) != 1 {
		t.Fatalf("empty event wrote a worklog")
	}
}

func TestProjectMemoryWorklogRotationPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	stale := filepath.Join(project.Root, "worklog", "2020-01-01.md")
	if err := os.WriteFile(stale, []byte("# 工作日志 2020-01-01\n"), 0o644); err != nil {
		t.Fatalf("seed stale: %v", err)
	}
	project.LogWork("触发轮转", "")
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale worklog not rotated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project.Root, "archive", "2020-01-01.md")); err != nil {
		t.Fatalf("archived worklog missing: %v", err)
	}
}

func TestProjectMemoryStateAndFormatContextPort(t *testing.T) {
	project, err := NewProjectMemory(t.TempDir())
	if err != nil {
		t.Fatalf("new project memory: %v", err)
	}
	if state := project.ReadState(); state != "" {
		t.Fatalf("fresh state %q", state)
	}
	if context := project.FormatContext(); context != "" {
		t.Fatalf("fresh context %q", context)
	}
	project.UpdateState("正在重构记忆模块，下一步接入 CLI")
	context := project.FormatContext()
	if !strings.Contains(context, "[项目当前状态]") || !strings.Contains(context, "正在重构记忆模块") {
		t.Fatalf("state context %q", context)
	}
	project.UpdateState("   ")
	if !strings.Contains(project.ReadState(), "正在重构记忆模块") {
		t.Fatalf("blank update wiped state %q", project.ReadState())
	}
	if _, err := project.AddEntry("memo", "用 pnpm 而不是 npm", ""); err != nil {
		t.Fatalf("add memo: %v", err)
	}
	context = project.FormatContext()
	if !strings.Contains(context, "[项目记忆索引]") || !strings.Contains(context, "pnpm") {
		t.Fatalf("index context %q", context)
	}
}

func TestProjectMemoryManagerIntegrationPort(t *testing.T) {
	workspace := t.TempDir()
	settings := config.Default()
	manager := NewManager(&settings, "test", workspace, NewShortTerm(50, 0, ""), nil, nil)
	if manager.Project == nil {
		t.Fatalf("project missing")
	}
	if _, err := manager.Project.AddEntry("memo", "用 pnpm 而不是 npm", ""); err != nil {
		t.Fatalf("add memo: %v", err)
	}
	context := manager.InitSession("怎么构建")
	if !strings.Contains(context, "[项目记忆索引]") || !strings.Contains(context, "pnpm") {
		t.Fatalf("context %q", context)
	}
}

func TestProjectMemoryConcludeWorklogPort(t *testing.T) {
	workspace := t.TempDir()
	project, err := NewProjectMemory(workspace)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	settings := config.Default()
	manager := &Manager{Project: project, Settings: &settings, closed: make(chan struct{})}
	manager.Conclude("请实现登录功能", "done", true)
	logs, err := filepath.Glob(filepath.Join(project.Root, "worklog", "*.md"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("worklog files = %v err=%v", logs, err)
	}
	raw, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(raw), "完成任务") || !strings.Contains(string(raw), "请实现登录功能") {
		t.Fatalf("worklog = %q", raw)
	}
	manager.Conclude("ignored", "done", false)
	manager.Project.LogWork("", "")
}
