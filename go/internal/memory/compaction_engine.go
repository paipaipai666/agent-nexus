package memory

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed assets/memory_segment_summarize.txt
var segmentPrompt string

var recoverableTools = map[string]bool{
	"file_read": true, "file_list": true, "file_write": true, "grep_search": true, "shell_exec": true,
	"web_search": true, "web_fetch": true, "history_search": true,
	"read": true, "bash": true, "grep": true, "glob": true, "edit": true, "write": true, "search": true,
}

var toolMessagePattern = regexp.MustCompile(`(?i)^Action:\s*([\w-]+)\[([^\]]*)\]`)

func ParseToolMessage(content string) (string, string) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "[") {
		if name, rest, ok := parseBracketToolMessage(trimmed); ok {
			return name, rest
		}
	}
	match := toolMessagePattern.FindStringSubmatch(trimmed)
	if match == nil {
		return "", ""
	}
	return match[1], match[2]
}

func IsRecoverableTool(name string) bool {
	return name != "" && recoverableTools[strings.ToLower(name)]
}

type SegmentIndexResult struct {
	Entries  [][3]any
	Archived []map[string]any
}

func SegmentSummarize(messages []Entry, llm Completer, keepRecent, segSize int, customInstructions string) *SegmentIndexResult {
	raw := []Entry{}
	indexedUpto := 0
	for _, message := range messages {
		if message.Metadata != nil {
			if indexed, _ := message.Metadata["memory_index"].(bool); indexed {
				if end, ok := intValueAny(message.Metadata["seg_end"]); ok && end > indexedUpto {
					indexedUpto = end
				}
				continue
			}
		}
		raw = append(raw, message)
	}
	toIndex := raw
	if keepRecent > 0 && len(raw) > keepRecent {
		toIndex = raw[:len(raw)-keepRecent]
	}
	if len(toIndex) == 0 {
		return &SegmentIndexResult{}
	}
	if segSize <= 0 {
		segSize = 20
	}
	result := &SegmentIndexResult{}
	failures := 0
	for offset := 0; offset < len(toIndex); offset += segSize {
		end := offset + segSize
		if end > len(toIndex) {
			end = len(toIndex)
		}
		segment := toIndex[offset:end]
		segStart := indexedUpto + offset
		segEnd := segStart + len(segment)
		lines := []string{}
		for _, message := range segment {
			lines = append(lines, message.Role+": "+message.Content)
		}
		prompt := strings.ReplaceAll(segmentPrompt, "{history}", strings.Join(lines, "\n"))
		if customInstructions != "" {
			prompt = "[压缩指令] " + customInstructions + "\n\n" + prompt
		}
		response := ""
		if llm != nil {
			response, _ = llm.Complete(prompt)
			response = strings.TrimSpace(response)
		}
		if response == "" {
			failures++
			excerpts := []string{}
			for _, message := range segment {
				content := []rune(message.Content)
				if len(content) > 200 {
					content = content[:200]
				}
				excerpts = append(excerpts, message.Role+": "+string(content))
			}
			response = "[未压缩原文]\n" + strings.Join(excerpts, "\n")
		}
		result.Entries = append(result.Entries, [3]any{segStart, segEnd, response})
	}
	if failures == len(result.Entries) {
		return nil
	}
	for index, message := range toIndex {
		result.Archived = append(result.Archived, map[string]any{
			"i": indexedUpto + index, "role": message.Role,
			"content": message.Content, "ts": message.TS,
		})
	}
	return result
}

func ExtractXMLTag(text, tag string) string {
	pattern := regexp.MustCompile(`(?is)<` + regexp.QuoteMeta(tag) + `>\s*(.*?)\s*</` + regexp.QuoteMeta(tag) + `>`)
	match := pattern.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	return match[1]
}

type CompactionEngine struct {
	Manager                *Manager
	Circuit                *CircuitBreaker
	MicrocompactsSinceOpen int
	Compacting             bool
	SnipFreedTokens        int
	RecentReads            []ReadPreview
	LastAPICallTS          float64
	OnCompact              func(map[string]any)
	OnAfterCompact         func()
	CtxMax                 int
	CompactThreshold       int
	TranscriptDir          string
	HistoryDir             string
}

type ReadPreview struct {
	Path    string
	Preview string
	TS      float64
}

func NewCompactionEngine(manager *Manager) *CompactionEngine {
	return &CompactionEngine{
		Manager: manager, Circuit: NewExponentialCircuitBreaker(3, 30, 120),
		CtxMax: 128000, CompactThreshold: 120000,
	}
}

func (e *CompactionEngine) EffectiveThreshold() int {
	if e.SnipFreedTokens > 0 {
		value := e.CompactThreshold - e.SnipFreedTokens
		half := e.CompactThreshold / 2
		if value < half {
			value = half
		}
		return value
	}
	return e.CompactThreshold
}

func (e *CompactionEngine) fire(event string, fields map[string]any) {
	if e.OnCompact == nil {
		return
	}
	payload := map[string]any{"event": event}
	for key, value := range fields {
		payload[key] = value
	}
	defer func() { _ = recover() }()
	e.OnCompact(payload)
}

func (e *CompactionEngine) MarkAPICall() {
	e.LastAPICallTS = float64(time.Now().UnixNano()) / 1e9
}

func (e *CompactionEngine) BridgeRead(filepath, preview string) {
	if len(preview) > 5000 {
		preview = preview[:5000]
	}
	e.RecentReads = append(e.RecentReads, ReadPreview{Path: filepath, Preview: preview, TS: float64(time.Now().UnixNano()) / 1e9})
	if len(e.RecentReads) > 20 {
		e.RecentReads = e.RecentReads[len(e.RecentReads)-20:]
	}
}

func (e *CompactionEngine) Snip() int {
	if e.Manager == nil || e.Manager.Settings == nil || !e.Manager.Settings.SnipEnabled {
		return 0
	}
	stm := e.Manager.ShortTerm
	if len(stm.All()) <= 14 {
		return 0
	}
	before := stm.TokenCount()
	if before == 0 {
		before = stm.EstimateTokens()
	}
	removed := stm.Snip(10)
	if removed > 0 {
		after := stm.TokenCount()
		if after == 0 {
			after = stm.EstimateTokens()
		}
		freed := before - after
		if freed > 0 {
			e.SnipFreedTokens += freed
		}
		e.fire("snip", map[string]any{"removed": removed, "freed_tokens": freed})
	}
	return removed
}

func (e *CompactionEngine) MicrocompactTimeBased(interval int) bool {
	if e.Manager == nil || e.Manager.Settings == nil {
		return false
	}
	if interval <= 0 {
		interval = e.Manager.Settings.TimeMicrocompactInterval
	}
	if e.LastAPICallTS <= 0 || float64(time.Now().UnixNano())/1e9-e.LastAPICallTS < float64(interval) {
		return false
	}
	before := e.Manager.ShortTerm.EstimateTokens()
	e.Microcompact()
	after := e.Manager.ShortTerm.EstimateTokens()
	e.fire("time_microcompact", map[string]any{"tokens_before": before, "elapsed": float64(time.Now().UnixNano())/1e9 - e.LastAPICallTS})
	return before != after
}

func (e *CompactionEngine) BuildProjection(messages []map[string]any) []map[string]any {
	tokens := 0
	if e.Manager != nil && e.Manager.ShortTerm != nil {
		tokens = e.Manager.ShortTerm.EstimateTokens()
	}
	return BuildProjection(messages, tokens, e.CtxMax, ParseToolMessage, IsRecoverableTool, messageImportance)
}

func messageImportance(message map[string]any, index, total int) float64 {
	entry := Entry{Role: stringValue(message["role"]), Content: stringValue(message["content"])}
	return computeImportance(entry, index, total)
}

func (e *CompactionEngine) Microcompact() {
	if e.Manager == nil || e.Manager.ShortTerm == nil {
		return
	}
	messages := entryMaps(e.Manager.ShortTerm.All())
	compacted, cleaned := MicrocompactMessages(messages, ParseToolMessage, IsRecoverableTool, messageImportance)
	if cleaned {
		e.Manager.ShortTerm.Replace(mapEntries(compacted))
	}
}

func (e *CompactionEngine) MaybeCompact(threshold int, customInstructions string, isAuto bool) int {
	if e.Manager == nil || e.Manager.ShortTerm == nil {
		return 0
	}
	if !e.Circuit.ShouldAllow() {
		e.Microcompact()
		return 0
	}
	if threshold <= 0 {
		threshold = e.EffectiveThreshold()
	}
	stm := e.Manager.ShortTerm
	before := stm.TokenCount()
	if before == 0 {
		before = stm.EstimateTokens()
	}
	if before < threshold || len(stm.All()) <= 4 {
		if e.Manager.Settings != nil && e.Manager.Settings.TimeMicrocompactInterval > 0 {
			e.MicrocompactTimeBased(0)
		}
		e.Circuit.RecordSuccess()
		return 0
	}
	e.Snip()
	if e.Manager.Settings != nil && e.Manager.Settings.TimeMicrocompactInterval > 0 {
		e.MicrocompactTimeBased(0)
	}
	e.Microcompact()
	messages := stm.All()
	if strings.TrimSpace(joinMessages(messages)) == "" {
		e.Circuit.RecordSuccess()
		return 0
	}
	e.WriteTranscript()
	e.DrainToLTM(messages)
	e.fire("start", map[string]any{"tokens_before": before})
	e.Compacting = true
	defer func() { e.Compacting = false }()
	segSize := 20
	if e.Manager.Settings != nil && e.Manager.Settings.MemoryIndexSegmentSize > 0 {
		segSize = e.Manager.Settings.MemoryIndexSegmentSize
	}
	var result *SegmentIndexResult
	if e.Manager.LLM != nil {
		result = SegmentSummarize(messages, e.Manager.LLM, 6, segSize, customInstructions)
	}
	if result == nil {
		e.Circuit.RecordFailure()
		e.fire("circuit_open", nil)
		return 0
	}
	e.ArchiveHistory(result.Archived)
	stm.CompactIndexed(result.Entries, 6)
	foldBudget := 4000
	if e.Manager.Settings != nil && e.Manager.Settings.MemoryIndexMaxTokens > 0 {
		foldBudget = e.Manager.Settings.MemoryIndexMaxTokens
	}
	if folded := stm.FoldIndex(foldBudget); folded > 0 {
		e.fire("index_folded", map[string]any{"folded": folded})
	}
	e.MicrocompactsSinceOpen = 0
	e.SnipFreedTokens = 0
	e.RecentReads = nil
	e.RestoreFiles()
	if e.OnAfterCompact != nil {
		defer func() { _ = recover() }()
		e.OnAfterCompact()
	}
	after := stm.TokenCount()
	if after == 0 {
		after = stm.EstimateTokens()
	}
	saved := before - after
	if saved < 0 {
		saved = 0
	}
	e.Circuit.RecordSuccess()
	e.fire("complete", map[string]any{"tokens_before": before, "tokens_after": after})
	return saved
}

func (e *CompactionEngine) RestoreFiles() {
	if e.Manager == nil || e.Manager.Settings == nil {
		return
	}
	maxFiles := e.Manager.Settings.PostCompactMaxFiles
	perFile := e.Manager.Settings.PostCompactTokenPerFile
	budget := e.Manager.Settings.PostCompactTokenBudget
	if maxFiles <= 0 || len(e.RecentReads) == 0 {
		return
	}
	seen := map[string]bool{}
	recent := []ReadPreview{}
	for index := len(e.RecentReads) - 1; index >= 0; index-- {
		read := e.RecentReads[index]
		if seen[read.Path] {
			continue
		}
		seen[read.Path] = true
		recent = append([]ReadPreview{read}, recent...)
		if len(recent) >= maxFiles {
			break
		}
	}
	totalTokens, restored := 0, 0
	restoredPaths := []string{}
	for _, read := range recent {
		if perFile > 0 && totalTokens+perFile > budget {
			break
		}
		raw, err := os.ReadFile(read.Path)
		content := read.Preview
		if err == nil {
			limit := perFile * 4
			if limit <= 0 || limit > len(raw) {
				limit = len(raw)
			}
			content = string(raw[:limit])
		}
		if content == "" {
			content = "[无法读取文件] " + read.Path
		}
		e.Manager.ShortTerm.Append("system", "[恢复文件] "+read.Path+"\n"+content, nil)
		totalTokens += perFile
		restored++
		restoredPaths = append(restoredPaths, read.Path)
	}
	if restored > 0 {
		e.fire("file_restore", map[string]any{"restored": restored, "files": restoredPaths})
	}
}

func (e *CompactionEngine) ArchiveHistory(archived []map[string]any) {
	if !e.Manager.CanWrite() || len(archived) == 0 || e.HistoryDir == "" {
		return
	}
	if err := os.MkdirAll(e.HistoryDir, 0o755); err != nil {
		return
	}
	path := filepath.Join(e.HistoryDir, e.Manager.SessionID+".jsonl")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	for _, message := range archived {
		raw, _ := json.Marshal(message)
		_, _ = file.Write(append(raw, '\n'))
	}
	e.fire("history_archived", map[string]any{"path": path, "count": len(archived)})
}

func (e *CompactionEngine) WriteTranscript() {
	if e.Manager == nil || !e.Manager.CanWrite() || e.Manager.Settings == nil || !e.Manager.Settings.TranscriptEnabled {
		return
	}
	if err := os.MkdirAll(e.TranscriptDir, 0o755); err != nil {
		return
	}
	path := filepath.Join(e.TranscriptDir, e.Manager.SessionID+"_compact_"+
		fmt.Sprintf("%d", time.Now().Unix())+".jsonl")
	lines := []string{}
	for _, message := range e.Manager.ShortTerm.All() {
		raw, _ := json.Marshal(message)
		lines = append(lines, string(raw))
	}
	_ = os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
	e.fire("transcript_saved", map[string]any{"path": path, "message_count": len(lines)})
}

func (e *CompactionEngine) DrainToLTM(messages []Entry) {
	if e.Manager.LongTerm == nil || !e.Manager.CanWrite() {
		return
	}
	drained := 0
	for index, message := range messages {
		if message.Role == "tool" {
			continue
		}
		if computeImportance(message, index, len(messages)) < 0.7 || len([]rune(message.Content)) < 20 {
			continue
		}
		content := []rune(message.Content)
		if len(content) > 2000 {
			content = content[:2000]
		}
		if _, err := e.Manager.LongTerm.SaveText(e.Manager.SessionID, string(content), "note", computeImportance(message, index, len(messages)), map[string]any{"drained_in_run": e.Manager.RunID()}); err == nil {
			drained++
		}
	}
	if drained > 0 {
		e.fire("ltm_drain", map[string]any{"drained": drained})
	}
}

func entryMaps(entries []Entry) []map[string]any {
	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		message := map[string]any{"role": entry.Role, "content": entry.Content, "ts": entry.TS}
		if entry.Metadata != nil {
			message["metadata"] = entry.Metadata
		}
		out = append(out, message)
	}
	return out
}

func mapEntries(messages []map[string]any) []Entry {
	out := make([]Entry, 0, len(messages))
	for _, message := range messages {
		entry := Entry{
			Role: stringValue(message["role"]), Content: stringValue(message["content"]),
			TS: floatValueAny(message["ts"]),
		}
		if metadata, ok := message["metadata"].(map[string]any); ok {
			entry.Metadata = metadata
		}
		out = append(out, entry)
	}
	return out
}

func joinMessages(entries []Entry) string {
	parts := make([]string, 0, len(entries))
	for _, entry := range entries {
		parts = append(parts, entry.Role+": "+entry.Content)
	}
	return strings.Join(parts, "\n")
}

func intValueAny(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	default:
		return 0, false
	}
}

func floatValueAny(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		return 0
	}
}
