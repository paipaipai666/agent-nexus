package memory

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Entry struct {
	Role     string         `json:"role"`
	Content  string         `json:"content"`
	TS       float64        `json:"ts"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

func newEntry(role, content string, metadata map[string]any) Entry {
	entry := Entry{Role: role, Content: content, TS: float64(time.Now().UnixNano()) / 1e9}
	if len(metadata) > 0 {
		entry.Metadata = metadata
	}
	return entry
}

func CountTokens(text string) int {
	cjk := 0
	ascii := 0
	other := 0
	for _, char := range text {
		switch {
		case char >= 0x4e00 && char <= 0x9fff:
			cjk++
		case unicode.IsLetter(char) || unicode.IsDigit(char):
			ascii++
		case unicode.IsSpace(char):
		default:
			other++
		}
	}
	return cjk + int(math.Ceil(float64(ascii)/4)) + other
}

func computeImportance(entry Entry, position, total int) float64 {
	weights := map[string]float64{"system": 0.9, "user": 0.8, "assistant": 0.5, "tool": 0.3}
	score := 0.0
	score += weights[entry.Role] * 0.4
	recency := 1.0
	if total > 1 {
		recency = float64(position) / float64(total-1)
	}
	score += recency * 0.3
	keywords := []string{"记住", "重要", "约束", "决策", "规则", "必须", "不要", "禁止",
		"优先", "关键", "核心", "目标", "需求", "偏好", "我是", "我叫"}
	for _, keyword := range keywords {
		if strings.Contains(entry.Content, keyword) {
			score += 0.2
			break
		}
	}
	if len([]rune(entry.Content)) > 500 {
		score += 0.1
	}
	if score > 1 {
		return 1
	}
	return score
}

type ShortTerm struct {
	mu          sync.RWMutex
	messages    []Entry
	maxMessages int
	maxTokens   int
	summary     string
	appendCount int
	tokenCount  int
	walPath     string
}

func NewShortTerm(maxMessages, maxTokens int, walPath string) *ShortTerm {
	if maxMessages <= 0 {
		maxMessages = 50
	}
	instance := &ShortTerm{maxMessages: maxMessages, maxTokens: maxTokens, walPath: walPath}
	instance.recoverWAL()
	return instance
}

func (s *ShortTerm) Append(role, content string, metadata map[string]any) {
	entry := newEntry(role, content, metadata)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokenCount += CountTokens(content)
	if len(s.messages) >= s.maxMessages {
		s.tokenCount -= CountTokens(s.messages[0].Content)
		s.messages = append(s.messages[:0], s.messages[1:]...)
	}
	s.messages = append(s.messages, entry)
	s.appendCount++
	if s.walPath != "" && s.appendCount%5 == 0 {
		s.flushWALLocked()
	}
}

func (s *ShortTerm) All() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Entry(nil), s.messages...)
}

func (s *ShortTerm) Messages() []map[string]any {
	entries := s.All()
	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		item := map[string]any{"role": entry.Role, "content": entry.Content, "ts": entry.TS}
		if entry.Metadata != nil {
			item["metadata"] = entry.Metadata
		}
		out = append(out, item)
	}
	return out
}

func (s *ShortTerm) Summary() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.summary
}

func (s *ShortTerm) TokenCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tokenCount
}

func (s *ShortTerm) MaxTokens() int {
	return s.maxTokens
}

func (s *ShortTerm) LastTS() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.messages) == 0 {
		return 0
	}
	return s.messages[len(s.messages)-1].TS
}

func (s *ShortTerm) EstimateTokens() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	total := 0
	for _, entry := range s.messages {
		total += CountTokens(entry.Content)
	}
	return total
}

func (s *ShortTerm) rewrite(head, recentPool []Entry, keepRecent int, summary string) {
	recent := []Entry{}
	if keepRecent > 0 && len(recentPool) > 0 {
		start := len(recentPool) - keepRecent
		if start < 0 {
			start = 0
		}
		recent = recentPool[start:]
	}
	s.messages = append(append([]Entry{}, head...), recent...)
	s.summary = summary
	s.recalcTokenCount()
}

func (s *ShortTerm) Compact(summary string, keepRecent int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := []Entry{newEntry("system", "[会话摘要] "+summary, nil)}
	s.rewrite(head, append([]Entry(nil), s.messages...), keepRecent, summary)
}

func (s *ShortTerm) CompactFull(summary string, auto bool, keepRecent int) {
	boundary := "对话已被手动压缩。以下是压缩后的摘要：\n\n"
	if auto {
		boundary = "本会话是从之前一次因上下文耗尽而中断的对话延续过来的。以下摘要概述了之前的对话内容：\n\n"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	head := []Entry{newEntry("system", boundary+summary, nil)}
	s.rewrite(head, append([]Entry(nil), s.messages...), keepRecent, summary)
}

func (s *ShortTerm) CompactIndexed(entries [][3]any, keepRecent int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	head := []Entry{}
	raw := []Entry{}
	for _, message := range s.messages {
		if message.Metadata != nil {
			if indexed, _ := message.Metadata["memory_index"].(bool); indexed {
				head = append(head, message)
				continue
			}
		}
		raw = append(raw, message)
	}
	parts := []string{}
	for _, item := range entries {
		start, _ := item[0].(int)
		end, _ := item[1].(int)
		summary, _ := item[2].(string)
		head = append(head, Entry{
			Role: "system", Content: "[历史索引 消息" + itoa(start+1) + "-" + itoa(end) + "] " + summary,
			TS:       float64(time.Now().UnixNano()) / 1e9,
			Metadata: map[string]any{"memory_index": true, "seg_start": start, "seg_end": end},
		})
		parts = append(parts, summary)
	}
	s.rewrite(head, raw, keepRecent, strings.Join(parts, "\n"))
}

func (s *ShortTerm) FoldIndex(maxTokens int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs := []Entry{}
	entries := []Entry{}
	raw := []Entry{}
	for _, message := range s.messages {
		if message.Metadata != nil {
			if archive, _ := message.Metadata["archive_dir"].(bool); archive {
				dirs = append(dirs, message)
				continue
			}
			if indexed, _ := message.Metadata["memory_index"].(bool); indexed {
				entries = append(entries, message)
				continue
			}
		}
		raw = append(raw, message)
	}
	total := 0
	for _, entry := range entries {
		total += CountTokens(entry.Content)
	}
	if total <= maxTokens {
		return 0
	}
	kept := []Entry{}
	accumulated := 0
	for index := len(entries) - 1; index >= 0; index-- {
		count := CountTokens(entries[index].Content)
		if accumulated+count > maxTokens {
			break
		}
		kept = append([]Entry{entries[index]}, kept...)
		accumulated += count
	}
	folded := entries[:len(entries)-len(kept)]
	if len(folded) == 0 {
		return 0
	}
	end := 0
	for _, entry := range folded {
		if value, ok := entry.Metadata["seg_end"].(float64); ok && int(value) > end {
			end = int(value)
		}
		if value, ok := entry.Metadata["seg_end"].(int); ok && value > end {
			end = value
		}
	}
	previous := 0
	for _, dir := range dirs {
		if value, ok := dir.Metadata["seg_end"].(float64); ok && int(value) > end {
			end = int(value)
		}
		switch value := dir.Metadata["folded_count"].(type) {
		case float64:
			previous += int(value)
		case int:
			previous += value
		case int64:
			previous += int(value)
		}
	}
	directory := Entry{
		Role: "system",
		Content: "[历史索引目录] 消息1-" + itoa(end) + " 的早期对话已折叠归档，共 " +
			itoa(previous+len(folded)) + " 段。若需要其中的具体细节（错误码/ID/路径/配置/人名/时间等），调用 history_search 工具用关键词检索原文。",
		TS: float64(time.Now().UnixNano()) / 1e9,
		Metadata: map[string]any{
			"memory_index": true, "archive_dir": true, "seg_start": 0, "seg_end": end,
			"folded_count": previous + len(folded),
		},
	}
	s.messages = append([]Entry{directory}, append(kept, raw...)...)
	s.recalcTokenCount()
	return len(folded)
}

func (s *ShortTerm) Snip(keepRecent int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) <= keepRecent {
		return 0
	}
	total := len(s.messages)
	tail := append([]Entry(nil), s.messages[total-keepRecent:]...)
	head := s.messages[:total-keepRecent]
	preserved := []Entry{}
	removed := 0
	for index, entry := range head {
		if computeImportance(entry, index, total) >= 0.65 {
			preserved = append(preserved, entry)
		} else {
			removed++
		}
	}
	if removed == 0 {
		return 0
	}
	marker := newEntry("system", "[上下文已裁剪] 此标记之前的对话历史已被移除，共移除 "+itoa(removed)+" 条消息。", nil)
	s.messages = append([]Entry{marker}, append(preserved, tail...)...)
	s.recalcTokenCount()
	return removed
}

func (s *ShortTerm) IsOverBudget() bool {
	return s.maxTokens > 0 && s.TokenCount() > s.maxTokens
}

func (s *ShortTerm) recalcTokenCount() {
	total := 0
	for _, entry := range s.messages {
		total += CountTokens(entry.Content)
	}
	s.tokenCount = total
}

func (s *ShortTerm) Replace(messages []Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append([]Entry(nil), messages...)
	s.recalcTokenCount()
	if s.walPath != "" {
		s.flushWALLocked()
	}
}

func (s *ShortTerm) LoadSnapshot(messages []Entry, summary string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary = summary
	s.messages = append([]Entry(nil), messages...)
	s.recalcTokenCount()
}

func (s *ShortTerm) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = nil
	s.summary = ""
	s.tokenCount = 0
}

func (s *ShortTerm) flushWALLocked() {
	if s.walPath == "" {
		return
	}
	payload := map[string]any{
		"messages":     s.messages,
		"summary":      s.summary,
		"append_count": s.appendCount,
		"token_count":  s.tokenCount,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	temp := s.walPath + ".tmp"
	if err := writeFile(temp, raw); err != nil {
		return
	}
	_ = renameFile(temp, s.walPath)
}

func (s *ShortTerm) recoverWAL() {
	if s.walPath == "" {
		return
	}
	raw, err := readFile(s.walPath)
	if err != nil {
		return
	}
	var payload struct {
		Messages    []Entry `json:"messages"`
		Summary     string  `json:"summary"`
		AppendCount int     `json:"append_count"`
		TokenCount  *int    `json:"token_count"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return
	}
	s.messages = payload.Messages
	s.summary = payload.Summary
	s.appendCount = payload.AppendCount
	if payload.TokenCount != nil {
		s.tokenCount = *payload.TokenCount
	} else {
		s.recalcTokenCount()
	}
	_ = removeFile(s.walPath)
}

func (s *ShortTerm) ToJSON() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	messages := s.messages
	if messages == nil {
		messages = []Entry{}
	}
	raw, _ := json.Marshal(map[string]any{"messages": messages, "summary": s.summary})
	return string(raw)
}

func ShortTermFromJSON(data string, maxMessages, maxTokens int) (*ShortTerm, error) {
	var payload struct {
		Messages []Entry `json:"messages"`
		Summary  string  `json:"summary"`
	}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		return nil, err
	}
	instance := NewShortTerm(maxMessages, maxTokens, "")
	instance.messages = payload.Messages
	instance.summary = payload.Summary
	instance.recalcTokenCount()
	return instance, nil
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	negative := value < 0
	if negative {
		value = -value
	}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}
