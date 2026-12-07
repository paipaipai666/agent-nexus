package trace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Span struct {
	TraceID      string         `json:"trace_id"`
	SpanID       string         `json:"span_id"`
	ParentSpanID string         `json:"parent_span_id"`
	Name         string         `json:"name"`
	StartTime    float64        `json:"start_time"`
	EndTime      float64        `json:"end_time"`
	LatencyMS    float64        `json:"latency_ms"`
	Input        map[string]any `json:"input"`
	Output       map[string]any `json:"output"`
	Metadata     map[string]any `json:"metadata"`
	ended        bool
}

type Context struct {
	TraceID string
	Spans   []*Span
	stack   []*Span
}

type Manager struct {
	Dir           string
	RetentionDays int
	mu            sync.Mutex
}

func NewManager(dir string, retentionDays int) *Manager {
	return &Manager{Dir: dir, RetentionDays: retentionDays}
}

func newID() string {
	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(raw)
}

func (m *Manager) Start(task string, metadata map[string]any) *Context {
	ctx := &Context{TraceID: newID()}
	root := &Span{
		TraceID: ctx.TraceID, SpanID: newID(), Name: "task",
		StartTime: now(), Input: map[string]any{"task": truncate(task, 5000)},
		Metadata: map[string]any{},
	}
	for key, value := range metadata {
		root.Metadata[key] = value
	}
	ctx.Spans = append(ctx.Spans, root)
	ctx.stack = append(ctx.stack, root)
	return ctx
}

func (m *Manager) StartSpan(ctx *Context, name string, input map[string]any) *Span {
	if ctx == nil {
		return nil
	}
	parent := ""
	if len(ctx.stack) > 0 {
		parent = ctx.stack[len(ctx.stack)-1].SpanID
	}
	span := &Span{
		TraceID: ctx.TraceID, SpanID: newID(), ParentSpanID: parent,
		Name: name, StartTime: now(), Input: input,
		Output: map[string]any{}, Metadata: map[string]any{},
	}
	ctx.Spans = append(ctx.Spans, span)
	ctx.stack = append(ctx.stack, span)
	return span
}

func (m *Manager) EndSpan(ctx *Context, span *Span, output, metadata map[string]any) {
	if ctx == nil || span == nil || span.ended {
		return
	}
	span.ended = true
	span.EndTime = now()
	span.LatencyMS = round2((span.EndTime - span.StartTime) * 1000)
	if output != nil {
		span.Output = output
	}
	if metadata != nil {
		span.Metadata = metadata
	}
	if len(ctx.stack) > 0 && ctx.stack[len(ctx.stack)-1].SpanID == span.SpanID {
		ctx.stack = ctx.stack[:len(ctx.stack)-1]
	} else {
		filtered := ctx.stack[:0]
		for _, item := range ctx.stack {
			if item.SpanID != span.SpanID {
				filtered = append(filtered, item)
			}
		}
		ctx.stack = filtered
	}
	m.writeSpan(span)
}

func (m *Manager) End(ctx *Context) {
	if ctx == nil {
		return
	}
	for len(ctx.stack) > 0 {
		span := ctx.stack[len(ctx.stack)-1]
		m.EndSpan(ctx, span, nil, nil)
	}
}

func (m *Manager) writeSpan(span *Span) {
	if m.Dir == "" {
		return
	}
	if span.ParentSpanID == "" && span.Name != "task" {
		span.TraceID = "orphan"
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return
	}
	path := m.filePath()
	raw, err := json.Marshal(span)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	file.Write(append(raw, '\n'))
}

func (m *Manager) filePath() string {
	date := time.Now().Format("2006-01-02")
	base := filepath.Join(m.Dir, date+".jsonl")
	const maxSize = 100 * 1024 * 1024
	info, err := os.Stat(base)
	if err != nil || info.Size() < maxSize {
		return base
	}
	for index := 1; ; index++ {
		rotated := filepath.Join(m.Dir, date+"_"+itoa(index)+".jsonl")
		info, err := os.Stat(rotated)
		if err != nil || info.Size() < maxSize {
			return rotated
		}
	}
}

func ReadSpans(dir string, days int) []Span {
	cutoff := float64(0)
	if days > 0 {
		cutoff = float64(time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".jsonl") {
			names = append(names, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	spans := []Span{}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var span Span
			if err := json.Unmarshal([]byte(line), &span); err != nil {
				continue
			}
			if span.StartTime >= cutoff {
				spans = append(spans, span)
			}
		}
	}
	return spans
}

func now() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

func round2(value float64) float64 {
	if value < 0 {
		return 0
	}
	return float64(int64(value*100+0.5)) / 100
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "...[truncated]"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	out := []byte{}
	for value > 0 {
		out = append([]byte{byte('0' + value%10)}, out...)
		value /= 10
	}
	return string(out)
}

func (s Span) Latency() float64 {
	if s.LatencyMS != 0 {
		return s.LatencyMS
	}
	if s.EndTime > s.StartTime {
		return round2((s.EndTime - s.StartTime) * 1000)
	}
	return 0
}

func (s *Span) MarkError(err error) {
	if s.Metadata == nil {
		s.Metadata = map[string]any{}
	}
	s.Metadata["status"] = "error"
	if err != nil {
		s.Metadata["error"] = err.Error()
	}
}

func TruncateText(text string, limit int) string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
