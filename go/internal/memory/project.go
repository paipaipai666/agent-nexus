package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const projectDirName = ".agentnexus"

const maxIndexLines = 200

const indexTemplate = "# 项目记忆索引\n\n<!-- 一行一条：[kind] YYYY-MM-DD 内容。会话开始只加载本文件；详情见 memo.md / decisions.md / lessons.md。 -->\n"
const memoTemplate = "# 项目备忘录\n\n<!-- 不可猜的命令、约定、landmines。只写从代码里看不出来的东西。 -->\n"
const decisionsTemplate = "# 决策记录\n\n<!-- 决策 + 理由 + 被否方案。append-only，几乎不删。 -->\n"
const lessonsTemplate = "# 踩坑记录\n\n<!-- 一行一坑，带 #tag 便于 grep。 -->\n"
const stateTemplate = "# 当前状态\n\n（暂无）\n"
const projectGitignore = "# Per-operator state — not committed to git\nworklog/\narchive/\nstate.md\n"

var kindFiles = map[string]string{"memo": "memo.md", "decision": "decisions.md", "lesson": "lessons.md"}
var kindLabels = map[string]string{"memo": "备忘", "decision": "决策", "lesson": "踩坑"}

type ProjectMemory struct {
	Workspace string
	Root      string
	mu        sync.Mutex
}

func NewProjectMemory(workspace string) (*ProjectMemory, error) {
	instance := &ProjectMemory{Workspace: workspace, Root: filepath.Join(workspace, projectDirName)}
	if err := instance.ensureLayout(); err != nil {
		return nil, err
	}
	return instance, nil
}

func (p *ProjectMemory) ensureLayout() error {
	if err := os.MkdirAll(filepath.Join(p.Root, "worklog"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(p.Root, "archive"), 0o755); err != nil {
		return err
	}
	files := map[string]string{
		"MEMORY.md": indexTemplate, "memo.md": memoTemplate,
		"decisions.md": decisionsTemplate, "lessons.md": lessonsTemplate,
		"state.md": stateTemplate, ".gitignore": projectGitignore,
	}
	for name, template := range files {
		path := filepath.Join(p.Root, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := os.WriteFile(path, []byte(template), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *ProjectMemory) ReadIndex() string {
	raw, err := os.ReadFile(filepath.Join(p.Root, "MEMORY.md"))
	if err != nil {
		return ""
	}
	text := string(raw)
	if len([]rune(text)) > 8000 {
		text = string([]rune(text)[:8000]) + "\n... (索引过长已截断)\n"
	}
	return strings.TrimSpace(text)
}

func (p *ProjectMemory) ReadState() string {
	raw, err := os.ReadFile(filepath.Join(p.Root, "state.md"))
	if err != nil {
		return ""
	}
	body := regexp.MustCompile(`(?m)^#.*$`).ReplaceAllString(string(raw), "")
	body = strings.TrimSpace(body)
	if body == "" || body == "（暂无）" {
		return ""
	}
	if len([]rune(body)) > 2000 {
		body = string([]rune(body)[:2000])
	}
	return body
}

func (p *ProjectMemory) FormatContext() string {
	index := p.ReadIndex()
	hasEntries := false
	for _, line := range strings.Split(index, "\n") {
		if strings.HasPrefix(line, "- [") {
			hasEntries = true
			break
		}
	}
	parts := []string{}
	if hasEntries {
		parts = append(parts, "[项目记忆索引] 本项目相关约定以此为准（优先级高于全局记忆），详情见 .agentnexus/ 目录\n"+index)
	}
	if state := p.ReadState(); state != "" {
		parts = append(parts, "[项目当前状态]\n"+state)
	}
	return strings.Join(parts, "\n\n")
}

func (p *ProjectMemory) AddEntry(kind, content, tags string) (bool, error) {
	file, ok := kindFiles[kind]
	if !ok {
		return false, fmt.Errorf("unknown entry kind: %q", kind)
	}
	lineContent := strings.Join(strings.Fields(content), " ")
	if len([]rune(lineContent)) < 2 {
		return false, nil
	}
	date := time.Now().Format("2006-01-02")
	tagSuffix := ""
	if tags != "" {
		normalized := []string{}
		for _, tag := range strings.Fields(tags) {
			if !strings.HasPrefix(tag, "#") {
				tag = "#" + tag
			}
			normalized = append(normalized, tag)
		}
		tagSuffix = " " + strings.Join(normalized, " ")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	topicPath := filepath.Join(p.Root, file)
	existing, _ := os.ReadFile(topicPath)
	if strings.Contains(string(existing), lineContent) {
		return false, nil
	}
	handle, err := os.OpenFile(topicPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return false, err
	}
	_, err = handle.WriteString("- " + date + " " + lineContent + tagSuffix + "\n")
	handle.Close()
	if err != nil {
		return false, err
	}
	return true, p.appendIndex(kind, date, lineContent)
}

func (p *ProjectMemory) appendIndex(kind, date, content string) error {
	indexPath := filepath.Join(p.Root, "MEMORY.md")
	entry := fmt.Sprintf("- [%s] %s %s", kind, date, string([]rune(content)[:minInt(len([]rune(content)), 100)]))
	raw, err := os.ReadFile(indexPath)
	lines := indexTemplate[:len(indexTemplate)-1]
	if err == nil && len(raw) > 0 {
		lines = string(raw)
	}
	split := strings.Split(strings.TrimRight(lines, "\n"), "\n")
	split = append(split, entry)
	if len(split) > maxIndexLines {
		headerEnd := 0
		for index, line := range split {
			if strings.HasPrefix(line, "- [") {
				headerEnd = index
				break
			}
		}
		keep := maxIndexLines - headerEnd
		split = append(split[:headerEnd], split[len(split)-keep:]...)
	}
	return os.WriteFile(indexPath, []byte(strings.Join(split, "\n")+"\n"), 0o644)
}

func (p *ProjectMemory) LogWork(event, details string) {
	eventLine := strings.Join(strings.Fields(event), " ")
	if eventLine == "" {
		return
	}
	now := time.Now()
	date := now.Format("2006-01-02")
	suffix := ""
	if details = strings.Join(strings.Fields(details), " "); details != "" {
		suffix = " — " + details
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	path := filepath.Join(p.Root, "worklog", date+".md")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		_ = os.WriteFile(path, []byte("# 工作日志 "+date+"\n\n"), 0o644)
	}
	handle, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, _ = handle.WriteString("- " + now.Format("15:04") + " " + eventLine + suffix + "\n")
		handle.Close()
	}
	p.rotateWorklogs(now)
}

func (p *ProjectMemory) rotateWorklogs(now time.Time) {
	entries, err := os.ReadDir(filepath.Join(p.Root, "worklog"))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		date, err := time.Parse("2006-01-02", strings.TrimSuffix(entry.Name(), ".md"))
		if err != nil {
			continue
		}
		if now.Sub(date) > 14*24*time.Hour {
			_ = os.Rename(filepath.Join(p.Root, "worklog", entry.Name()),
				filepath.Join(p.Root, "archive", entry.Name()))
		}
	}
}

func (p *ProjectMemory) UpdateState(summary string) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return
	}
	now := time.Now().Format("2006-01-02 15:04")
	text := "# 当前状态\n\n更新于 " + now + "\n\n" + summary + "\n"
	p.mu.Lock()
	defer p.mu.Unlock()
	path := filepath.Join(p.Root, "state.md")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, []byte(text), 0o644); err != nil {
		return
	}
	_ = os.Rename(temp, path)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
