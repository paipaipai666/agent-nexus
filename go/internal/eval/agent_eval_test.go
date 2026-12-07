package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentnexus/internal/trace"
)

func TestEvaluateAgentTraces(t *testing.T) {
	directory := t.TempDir()
	spans := []trace.Span{
		{TraceID: "tr1", Name: "task", Input: map[string]any{"task": "answer this"}, Output: map[string]any{"answer": "done"}, Metadata: map[string]any{"status": "ok"}, LatencyMS: 100},
		{TraceID: "tr1", Name: "llm", Metadata: map[string]any{"status": "ok", "input_tokens": 10, "output_tokens": 5, "tools": []any{"file_read"}}, LatencyMS: 40},
		{TraceID: "tr1", Name: "tool", Input: map[string]any{"tool_name": "file_read"}, Metadata: map[string]any{"status": "error"}, LatencyMS: 5},
		{TraceID: "tr2", Name: "task", Input: map[string]any{"task": "second"}, Metadata: map[string]any{"status": "ok"}, LatencyMS: 50},
		{TraceID: "tr2", Name: "llm", Metadata: map[string]any{"status": "error", "input_tokens": 3, "output_tokens": 1, "tools": []any{}}, LatencyMS: 10},
	}
	file, err := os.Create(filepath.Join(directory, "2026-01-01.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	start := float64(time.Now().Unix())
	for index := range spans {
		spans[index].StartTime = start + float64(index)
		span := spans[index]
		raw, _ := json.Marshal(span)
		file.Write(append(raw, '\n'))
	}
	file.Close()
	report := EvaluateAgentTraces(directory, 30, "")
	if report.TotalTraces != 2 {
		t.Fatalf("traces: %+v", report)
	}
	if report.AnswerRate != 1.0 || report.ErrorRate != 0.5 {
		t.Fatalf("rates: %+v", report)
	}
	if report.ToolBreakdown["file_read"]["errors"] != 1 {
		t.Fatalf("tool breakdown: %+v", report.ToolBreakdown)
	}
}
