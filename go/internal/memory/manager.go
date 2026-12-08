package memory

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/config"
)

//go:embed assets/memory_extract.txt
var extractPrompt string

//go:embed assets/memory_gate.txt
var gatePrompt string

type Completer interface {
	Complete(prompt string) (string, error)
}

type Manager struct {
	SessionID       string
	Settings        *config.Config
	ShortTerm       *ShortTerm
	LongTerm        *LongTerm
	Project         *ProjectMemory
	LLM             Completer
	Engine          *CompactionEngine
	Workspace       string
	lastWrites      int64
	mu              sync.Mutex
	closeOnce       sync.Once
	closed          chan struct{}
	extractionQueue chan extractionJob
}

type extractionJob struct {
	question string
	answer   string
	future   *ExtractionFuture
}

type ExtractionFuture struct {
	mu        sync.Mutex
	done      chan struct{}
	cancelled bool
	closed    bool
}

func NewExtractionFuture() *ExtractionFuture {
	return &ExtractionFuture{done: make(chan struct{})}
}

func (f *ExtractionFuture) Done() <-chan struct{} { return f.done }

func (f *ExtractionFuture) Wait() { <-f.done }

func (f *ExtractionFuture) Cancelled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelled
}

func (f *ExtractionFuture) finish(cancelled bool) {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	f.cancelled = cancelled
	close(f.done)
	f.mu.Unlock()
}

func NewManager(settings *config.Config, sessionID, workspace string, dbShortTerm *ShortTerm, longTerm *LongTerm, llm Completer) *Manager {
	manager := &Manager{
		SessionID: sessionID, Settings: settings, ShortTerm: dbShortTerm,
		LongTerm: longTerm, LLM: llm, Workspace: workspace, closed: make(chan struct{}),
	}
	if workspace != "" {
		if project, err := NewProjectMemory(workspace); err == nil {
			manager.Project = project
		}
	}
	if longTerm != nil {
		manager.lastWrites = longTerm.WriteCounter()
	}
	manager.Engine = NewCompactionEngine(manager)
	manager.extractionQueue = make(chan extractionJob, 64)
	go manager.extractionWorker()
	return manager
}

func (m *Manager) BeginTurn() {
}

func (m *Manager) ExportSnapshot() string {
	return m.ShortTerm.ToJSON()
}

func (m *Manager) RestoreSnapshot(snapshot string) bool {
	instance, err := ShortTermFromJSON(snapshot, 50, 0)
	if err != nil {
		return false
	}
	m.ShortTerm.LoadSnapshot(instance.All(), instance.Summary())
	return true
}

func (m *Manager) InitSession(question string) string {
	parts := []string{}
	if m.Project != nil {
		if context := m.Project.FormatContext(); context != "" {
			parts = append(parts, context)
		}
	}
	if block := m.ltmContextBlock(question); block != "" {
		parts = append(parts, block)
	}
	return strings.Join(parts, "\n")
}

func (m *Manager) ltmContextBlock(question string) string {
	if m.LongTerm == nil {
		return ""
	}
	query := question
	if summary := m.ShortTerm.Summary(); summary != "" {
		query = truncateRunes(summary, 300) + " " + question
	}
	memories, err := m.LongTerm.SearchText(query, "", 5, 0.5)
	if err != nil || len(memories) == 0 {
		return ""
	}
	m.lastWrites = m.LongTerm.WriteCounter()
	labels := map[string]string{"fact": "事实", "preference": "偏好", "note": "笔记"}
	lines := []string{}
	hasStrong := false
	for _, item := range memories {
		category := stringValue(item["category"])
		label := labels[category]
		if label == "" {
			label = category
		}
		score := floatValue(item["_score"], 0)
		stars := "★☆☆"
		if score >= 0.7 {
			stars = "★★★"
			hasStrong = true
		} else if score >= 0.5 {
			stars = "★★☆"
		}
		lines = append(lines, fmt.Sprintf("- %s [%s] %s", stars, label, stringValue(item["content"])))
	}
	header := "相关历史记忆:\n"
	if hasStrong {
		header = "相关历史记忆 (★越多越相关):\n"
	}
	return header + strings.Join(lines, "\n") + "\n"
}

func (m *Manager) HasNewMemories() bool {
	if m.LongTerm == nil {
		return false
	}
	return m.LongTerm.WriteCounter() > m.lastWrites
}

func (m *Manager) RefreshLTMContext(question string) string {
	return m.InitSession(question)
}

func (m *Manager) Append(role, content string, metadata map[string]any) {
	if role == "tool" && m.Settings != nil && m.Settings.OffloadEnabled {
		if len([]byte(content)) > m.Settings.LargeResultThreshold {
			content = m.offloadLargeResult(content)
		}
	}
	m.ShortTerm.Append(role, content, metadata)
}

func toolTagPrefix(content string) string {
	if name, _, ok := parseBracketToolMessage(strings.TrimSpace(content)); ok {
		return "[" + name + "] "
	}
	return ""
}

func (m *Manager) offloadLargeResult(content string) string {
	base := ""
	if m.Settings != nil {
		base = filepath.Dir(m.Settings.ChromaPersistDir)
	}
	dir := filepath.Join(base, "offload")
	_ = os.MkdirAll(dir, 0o755)
	cleanupStaleOffloads(dir)
	path := filepath.Join(dir, fmt.Sprintf("%s_%d.txt", m.SessionID, time.Now().UnixMilli()))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return content
	}
	tag := toolTagPrefix(content)
	body := content[len(tag):]
	preview := string([]rune(body)[:minInt(len([]rune(body)), 500)])
	return tag + fmt.Sprintf("[工具结果已缓存] 文件: %s\n预览(前500字符): %s", path, preview)
}

func cleanupStaleOffloads(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func (m *Manager) EstimateSTMTokens() int {
	return m.ShortTerm.EstimateTokens()
}

func (m *Manager) BuildProjection(messages []Entry) []Entry {
	if m.Engine == nil {
		return append([]Entry(nil), messages...)
	}
	return mapEntries(m.Engine.BuildProjection(entryMaps(messages)))
}

func (m *Manager) MaybeCompact(threshold int, customInstructions string, isAuto bool) int {
	if m.Engine == nil {
		return 0
	}
	return m.Engine.MaybeCompact(threshold, customInstructions, isAuto)
}

func (m *Manager) MarkAPICall() {
	if m.Engine != nil {
		m.Engine.MarkAPICall()
	}
}

func (m *Manager) Snip() int {
	if m.Engine == nil {
		return 0
	}
	return m.Engine.Snip()
}

func (m *Manager) Microcompact() {
	if m.Engine != nil {
		m.Engine.Microcompact()
	}
}

func (m *Manager) BridgeRead(filepath, preview string) {
	if m.Engine != nil {
		m.Engine.BridgeRead(filepath, preview)
	}
}

func (m *Manager) WriteTranscript() {
	if m.Engine != nil {
		m.Engine.WriteTranscript()
	}
}

func (m *Manager) MicrocompactTimeBased(interval int) bool {
	if m.Engine == nil {
		return false
	}
	return m.Engine.MicrocompactTimeBased(interval)
}

func (m *Manager) Conclude(question, answer string, allowMemory bool) {
	m.ConcludeAsync(question, answer, allowMemory)
}

func (m *Manager) ConcludeAsync(question, answer string, allowMemory bool) *ExtractionFuture {
	future := NewExtractionFuture()
	if allowMemory && m.Project != nil {
		questionRunes := []rune(strings.TrimSpace(question))
		if len(questionRunes) > 80 {
			questionRunes = questionRunes[:80]
		}
		m.Project.LogWork("完成任务", string(questionRunes))
	}
	if !allowMemory || answer == "" || m.LongTerm == nil {
		future.finish(false)
		return future
	}
	if m.extractionQueue == nil {
		go func() {
			m.runExtraction(question, answer)
			future.finish(false)
		}()
		return future
	}
	select {
	case <-m.closed:
		future.finish(true)
		return future
	default:
	}
	select {
	case <-m.closed:
		future.finish(true)
	case m.extractionQueue <- extractionJob{question: question, answer: answer, future: future}:
	}
	return future
}

func (m *Manager) extractionWorker() {
	for {
		select {
		case <-m.closed:
			return
		case job := <-m.extractionQueue:
			m.runExtraction(job.question, job.answer)
			if job.future != nil {
				job.future.finish(false)
			}
		}
	}
}

func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		close(m.closed)
		if m.extractionQueue != nil {
			for {
				select {
				case job := <-m.extractionQueue:
					if job.future != nil {
						job.future.finish(true)
					}
				default:
					return
				}
			}
		}
	})
}

func (m *Manager) runExtraction(question, answer string) {
	select {
	case <-m.closed:
		return
	default:
	}
	if !m.shouldExtract(question, answer) {
		return
	}
	if m.LLM == nil {
		return
	}
	prompt := strings.ReplaceAll(extractPrompt, "{question}", question)
	prompt = strings.ReplaceAll(prompt, "{answer}", answer)
	response, err := m.LLM.Complete(prompt)
	if err != nil || strings.TrimSpace(response) == "" {
		return
	}
	SaveExtractedMemories(parseMemoryPayload(response), m.LongTerm, m.SessionID, func() bool {
		select {
		case <-m.closed:
			return true
		default:
			return false
		}
	})
}

var strongSignals = []string{"记住", "我叫", "我的名字", "我是", "我喜欢", "我不喜欢", "我讨厌",
	"以后都", "以后", "别再", "总是", "永远", "习惯用", "偏好"}
var skipPatterns = []string{"怎么", "如何", "帮我", "查一下", "搜索", "运行", "执行"}

func (m *Manager) shouldExtractRules(question, answer string) string {
	combined := question + answer
	for _, signal := range strongSignals {
		if strings.Contains(combined, signal) {
			return "yes"
		}
	}
	if len([]rune(strings.TrimSpace(answer))) < 5 {
		return "no"
	}
	if len([]rune(strings.TrimSpace(answer))) < 50 {
		for _, pattern := range skipPatterns {
			if strings.Contains(question, pattern) {
				return "no"
			}
		}
	}
	trimmed := strings.TrimSpace(question)
	for _, suffix := range []string{"？", "?", "吗", "呢"} {
		if strings.HasSuffix(trimmed, suffix) {
			return "no"
		}
	}
	return "uncertain"
}

func (m *Manager) shouldExtract(question, answer string) bool {
	rule := m.shouldExtractRules(question, answer)
	if rule == "no" {
		return false
	}
	if m.Settings == nil || !m.Settings.MemoryLLMGate {
		return rule == "yes"
	}
	if m.LLM == nil {
		return false
	}
	prompt := strings.ReplaceAll(gatePrompt, "{question}", truncateRunes(question, 500))
	prompt = strings.ReplaceAll(prompt, "{answer}", truncateRunes(answer, 500))
	response, err := m.LLM.Complete(prompt)
	if err != nil {
		return false
	}
	normalized := strings.ToLower(strings.Trim(strings.TrimSpace(response), "\"'."))
	return strings.HasPrefix(normalized, "yes")
}

type memoryItem struct {
	category   string
	importance float64
	content    string
	metadata   map[string]any
}

func iterMemoryItems(data map[string]any) []memoryItem {
	categories := []struct {
		name       string
		importance float64
	}{{"fact", 0.85}, {"preference", 0.9}, {"note", 0.7}}
	out := []memoryItem{}
	for _, category := range categories {
		raw, _ := data[category.name].([]any)
		for _, item := range raw {
			content := ""
			context := ""
			switch value := item.(type) {
			case string:
				content = value
			case map[string]any:
				if text, ok := value["content"].(string); ok {
					content = text
				} else if text, ok := value["text"].(string); ok {
					content = text
				}
				if text, ok := value["context"].(string); ok {
					context = strings.TrimSpace(text)
				}
			}
			content = strings.TrimSpace(content)
			if len([]rune(content)) < 5 {
				continue
			}
			metadata := map[string]any{}
			if context != "" {
				metadata["context"] = context
			}
			out = append(out, memoryItem{category: category.name, importance: category.importance, content: content, metadata: metadata})
		}
	}
	return out
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
