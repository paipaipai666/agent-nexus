package observability

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentnexus/internal/trace"
)

// Ports tests/unit/test_observability_stats.py. The aggregation API
// (TokenStats/compute_stats) has no observability equivalent; only the trace
// JSONL data-shape cases can run against trace.ReadSpans.
func writeSpanFile(t *testing.T, dir, name string, spans ...map[string]any) {
	t.Helper()
	content := ""
	for _, span := range spans {
		raw, err := json.Marshal(span)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		content += string(raw) + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestReadSpansMissingAndEmptyDirPort(t *testing.T) {
	if spans := trace.ReadSpans(filepath.Join(t.TempDir(), "nonexistent"), 7); len(spans) != 0 {
		t.Fatalf("expected no spans, got %+v", spans)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "2025-01-01.jsonl"), nil, 0o644); err != nil {
		t.Fatalf("write empty: %v", err)
	}
	if spans := trace.ReadSpans(dir, 7); len(spans) != 0 {
		t.Fatalf("expected no spans from empty file, got %+v", spans)
	}
}

func TestReadSpansStatsMetadataShapePort(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().Unix())
	writeSpanFile(t, dir, "2025-01-01.jsonl",
		map[string]any{
			"trace_id": "trace-1", "name": "task", "start_time": now,
			"latency_ms": 100.0, "input": map[string]any{}, "output": map[string]any{},
			"metadata": map[string]any{"input_tokens": 100, "output_tokens": 50, "model": "deepseek-v4-flash"},
		},
		map[string]any{
			"trace_id": "trace-1", "name": "llm", "start_time": now,
			"latency_ms": 100.0, "input": map[string]any{}, "output": map[string]any{},
			"metadata": map[string]any{
				"input_tokens": 100, "output_tokens": 50, "model": "deepseek-v4-flash",
				"cache_hit_tokens": 800, "cache_miss_tokens": 200,
			},
		},
	)
	spans := trace.ReadSpans(dir, 0)
	if len(spans) != 2 {
		t.Fatalf("spans %+v", spans)
	}
	for _, span := range spans {
		if span.TraceID != "trace-1" || span.Metadata["model"] != "deepseek-v4-flash" {
			t.Fatalf("span metadata shape: %+v", span)
		}
		if span.Metadata["input_tokens"] != float64(100) || span.Metadata["output_tokens"] != float64(50) {
			t.Fatalf("token metadata not preserved as numbers: %+v", span.Metadata)
		}
	}
	llm := spans[1]
	if llm.Metadata["cache_hit_tokens"] != float64(800) || llm.Metadata["cache_miss_tokens"] != float64(200) {
		t.Fatalf("cache metadata: %+v", llm.Metadata)
	}
}

func TestReadSpansByDateFilesPort(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().Unix())
	writeSpanFile(t, dir, "2025-01-01.jsonl", map[string]any{
		"trace_id": "trace-1", "name": "task", "start_time": now,
		"latency_ms": 10.0, "input": map[string]any{}, "output": map[string]any{},
		"metadata": map[string]any{"input_tokens": 100, "output_tokens": 50, "model": "deepseek-v4-flash"},
	})
	writeSpanFile(t, dir, "2025-01-02.jsonl", map[string]any{
		"trace_id": "trace-2", "name": "task", "start_time": now,
		"latency_ms": 10.0, "input": map[string]any{}, "output": map[string]any{},
		"metadata": map[string]any{"input_tokens": 200, "output_tokens": 100, "model": "deepseek-v3"},
	})
	spans := trace.ReadSpans(dir, 0)
	if len(spans) != 2 {
		t.Fatalf("expected spans from both date files, got %+v", spans)
	}
	newestFileFirst := []string{"trace-2", "trace-1"}
	if spans[0].TraceID != newestFileFirst[0] || spans[1].TraceID != newestFileFirst[1] {
		t.Fatalf("file order: %+v", spans)
	}
	if spans[0].Metadata["model"] != "deepseek-v3" || spans[1].Metadata["model"] != "deepseek-v4-flash" {
		t.Fatalf("model metadata: %+v", spans)
	}
}

func TestReadSpansFiltersByDaysPort(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().Unix())
	writeSpanFile(t, dir, "2025-01-01.jsonl",
		map[string]any{
			"trace_id": "trace-old", "name": "task", "start_time": 0.0,
			"latency_ms": 10.0, "input": map[string]any{}, "output": map[string]any{},
			"metadata": map[string]any{"input_tokens": 999, "output_tokens": 999},
		},
		map[string]any{
			"trace_id": "trace-new", "name": "task", "start_time": now,
			"latency_ms": 10.0, "input": map[string]any{}, "output": map[string]any{},
			"metadata": map[string]any{"input_tokens": 100, "output_tokens": 50},
		},
	)
	spans := trace.ReadSpans(dir, 7)
	if len(spans) != 1 || spans[0].TraceID != "trace-new" {
		t.Fatalf("days filter: %+v", spans)
	}
	if all := trace.ReadSpans(dir, 0); len(all) != 2 {
		t.Fatalf("no-days read should include all: %+v", all)
	}
}

func TestReadSpansSkipsBadJSONPort(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().Unix())
	validA, _ := json.Marshal(map[string]any{
		"trace_id": "trace-1", "name": "task", "start_time": now,
		"latency_ms": 10.0, "metadata": map[string]any{"input_tokens": 100},
	})
	validB, _ := json.Marshal(map[string]any{
		"trace_id": "trace-2", "name": "task", "start_time": now,
		"latency_ms": 10.0, "metadata": map[string]any{"input_tokens": 200},
	})
	content := fmt.Sprintf("%s\nthis is not valid json\n\n%s\n", validA, validB)
	if err := os.WriteFile(filepath.Join(dir, "2025-01-01.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	spans := trace.ReadSpans(dir, 0)
	if len(spans) != 2 || spans[0].TraceID != "trace-1" || spans[1].TraceID != "trace-2" {
		t.Fatalf("bad json handling: %+v", spans)
	}
}

func TestComputeStatsPort(t *testing.T) {
	dir := t.TempDir()
	now := float64(time.Now().Unix())
	writeSpanFile(t, dir, "2025-01-01.jsonl",
		map[string]any{
			"trace_id": "t1", "name": "task", "start_time": now, "latency_ms": 100.0,
			"metadata": map[string]any{"status": "ok"},
		},
		map[string]any{
			"trace_id": "t1", "name": "task", "start_time": now, "latency_ms": 300.0,
			"metadata": map[string]any{"status": "error"},
		},
		map[string]any{
			"trace_id": "t1", "name": "llm", "start_time": now, "latency_ms": 20.0,
			"metadata": map[string]any{
				"model": "m", "input_tokens": 100, "output_tokens": 50,
				"cache_hit_tokens": 80, "cache_miss_tokens": 20, "context_length": 1000,
			},
		},
		map[string]any{
			"trace_id": "t1", "name": "tool", "start_time": now, "latency_ms": 5.0,
			"metadata": map[string]any{"status": "error"},
		},
	)
	stats := ComputeStats(dir, 7)
	if stats["total_tasks"] != 2 || stats["task_success_count"] != 1 {
		t.Fatalf("tasks = %v", stats)
	}
	if stats["total_input_tokens"] != 100 || stats["total_output_tokens"] != 50 {
		t.Fatalf("tokens = %v", stats)
	}
	if stats["tool_total_count"] != 1 || stats["tool_error_count"] != 1 || stats["tool_failure_rate"] != 1.0 {
		t.Fatalf("tools = %v", stats)
	}
	if stats["cache_hit_rate"] != 0.8 || stats["max_context_length"] != 1000 {
		t.Fatalf("cache/context = %v", stats)
	}
	byModel, _ := stats["by_model"].(map[string]map[string]any)
	if byModel["m"]["tasks"] != 1 {
		t.Fatalf("by_model = %v", byModel)
	}
	byDate, _ := stats["by_date"].(map[string]map[string]map[string]any)
	found := false
	for _, models := range byDate {
		for _, entry := range models {
			if entry["input"] == 100 && entry["output"] == 50 {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("by_date = %v", byDate)
	}
}
