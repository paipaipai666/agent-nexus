package memory

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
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
	for _, dir := range []string{p.Root, filepath.Join(p.Root, "worklog"), filepath.Join(p.Root, "archive")} {
		if err := os.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("invalid project memory directory: %s", dir)
		}
	}
	files := map[string]string{
		"MEMORY.md": indexTemplate, "memo.md": memoTemplate,
		"decisions.md": decisionsTemplate, "lessons.md": lessonsTemplate,
		"state.md": stateTemplate, ".gitignore": projectGitignore,
	}
	for name, template := range files {
		path := filepath.Join(p.Root, name)
		if info, err := os.Lstat(path); os.IsNotExist(err) {
			if err := os.WriteFile(path, []byte(template), 0o644); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid project memory file: %s", name)
		}
	}
	return nil
}

func (p *ProjectMemory) readBounded(name string, limit int64, tail bool) (string, bool, error) {
	root, err := os.OpenRoot(p.Workspace)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	path := filepath.Join(projectDirName, name)
	info, err := root.Lstat(path)
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("invalid memory file")
	}
	f, err := root.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	short := info.Size() > limit
	if short && tail {
		if _, err = f.Seek(-limit, io.SeekEnd); err != nil {
			return "", false, err
		}
	}
	raw := make([]byte, min(info.Size(), limit))
	_, err = io.ReadFull(f, raw)
	if err != nil {
		return "", false, err
	}
	text := string(raw)
	if short {
		if tail {
			_, text, _ = strings.Cut(text, "\n")
		} else if end := strings.LastIndexByte(text, '\n'); end >= 0 {
			text = text[:end]
		} else {
			text = ""
		}
	}
	if !utf8.ValidString(text) {
		return "", short, fmt.Errorf("invalid UTF-8 in memory file")
	}
	return MaskText(text), short, nil
}

func (p *ProjectMemory) ReadIndex() string {
	text, _, _ := p.readBounded("MEMORY.md", 32*1024, true)
	return strings.TrimSpace(text)
}

func (p *ProjectMemory) ReadState() string {
	text, _, _ := p.readBounded("state.md", 8192, false)
	return stateBody(text)
}

var stateHeading = regexp.MustCompile(`(?m)^#.*$`)

func stateBody(text string) string {
	body := stateHeading.ReplaceAllString(text, "")
	body = strings.TrimSpace(body)
	if body == "" || body == "（暂无）" {
		return ""
	}
	return body
}

func (p *ProjectMemory) FormatContext() string {
	var turn TurnMemory
	turn.selectProject(p)
	return turn.Project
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
	root, err := os.OpenRoot(p.Workspace)
	if err != nil {
		return false, err
	}
	defer root.Close()
	topicPath := filepath.Join(projectDirName, file)
	existing, err := root.ReadFile(topicPath)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if strings.Contains(string(existing), lineContent) {
		return false, nil
	}
	handle, err := root.OpenFile(topicPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return false, err
	}
	_, err = handle.WriteString("- " + date + " " + lineContent + tagSuffix + "\n")
	handle.Close()
	if err != nil {
		return false, err
	}
	return true, p.appendIndex(root, kind, date, lineContent)
}

func (p *ProjectMemory) appendIndex(root *os.Root, kind, date, content string) error {
	indexPath := filepath.Join(projectDirName, "MEMORY.md")
	entry := fmt.Sprintf("- [%s] %s %s", kind, date, string([]rune(content)[:minInt(len([]rune(content)), 100)]))
	raw, err := root.ReadFile(indexPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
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
		if headerEnd < maxIndexLines {
			keep := maxIndexLines - headerEnd
			split = append(split[:headerEnd], split[len(split)-keep:]...)
		}
	}
	return root.WriteFile(indexPath, []byte(strings.Join(split, "\n")+"\n"), 0o644)
}

func (p *ProjectMemory) LogWork(event, details string) error {
	eventLine := strings.Join(strings.Fields(event), " ")
	if eventLine == "" {
		return nil
	}
	now := time.Now()
	date := now.Format("2006-01-02")
	suffix := ""
	if details = strings.Join(strings.Fields(details), " "); details != "" {
		suffix = " — " + details
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := os.OpenRoot(p.Workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	path := filepath.Join(projectDirName, "worklog", date+".md")
	entry := "- " + now.Format("15:04") + " " + eventLine + suffix + "\n"
	handle, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		entry = "# 工作日志 " + date + "\n\n" + entry
	} else if os.IsExist(err) {
		info, statErr := root.Lstat(path)
		if statErr != nil {
			return statErr
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid worklog file: %s", path)
		}
		handle, err = root.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	}
	if err != nil {
		return err
	}
	_, writeErr := handle.WriteString(entry)
	closeErr := handle.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	p.rotateWorklogs(root, now)
	return nil
}

func (p *ProjectMemory) rotateWorklogs(root *os.Root, now time.Time) {
	dir, err := root.Open(filepath.Join(projectDirName, "worklog"))
	if err != nil {
		return
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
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
			_ = root.Rename(filepath.Join(projectDirName, "worklog", entry.Name()),
				filepath.Join(projectDirName, "archive", entry.Name()))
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
