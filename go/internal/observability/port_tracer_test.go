package observability

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/trace"
)

// Ports tests/unit/test_observability_tracer.py against internal/trace.

func TestTraceStartSpanCreatesSpanPort(t *testing.T) {
	manager := trace.NewManager("", 0)
	ctx := manager.Start("task", nil)
	span := manager.StartSpan(ctx, "op", map[string]any{"key": "value"})
	if span.Name != "op" {
		t.Fatalf("span name %q", span.Name)
	}
	if span.Input["key"] != "value" {
		t.Fatalf("span input %+v", span.Input)
	}
	if span.SpanID == "" {
		t.Fatal("span id is empty")
	}
	if len(ctx.Spans) != 2 {
		t.Fatalf("expected root and child span, got %d", len(ctx.Spans))
	}
}

func TestTraceEndSpanRecordsOutputAndMetadataPort(t *testing.T) {
	manager := trace.NewManager("", 0)
	ctx := manager.Start("task", nil)
	span := manager.StartSpan(ctx, "op", nil)
	manager.EndSpan(ctx, span, map[string]any{"result": "done"}, map[string]any{"status": "ok"})
	if span.Output["result"] != "done" || span.Metadata["status"] != "ok" {
		t.Fatalf("span output/metadata: %+v %+v", span.Output, span.Metadata)
	}
	if span.EndTime < span.StartTime {
		t.Fatalf("end before start: %+v", span)
	}
	found := false
	for _, candidate := range ctx.Spans {
		if candidate == span {
			found = true
		}
	}
	if !found {
		t.Fatal("ended span missing from context")
	}
}

func TestTraceSpanLatencyAfterEndPort(t *testing.T) {
	manager := trace.NewManager("", 0)
	ctx := manager.Start("task", nil)
	span := manager.StartSpan(ctx, "op", nil)
	time.Sleep(15 * time.Millisecond)
	manager.EndSpan(ctx, span, nil, nil)
	if span.LatencyMS <= 0 {
		t.Fatalf("latency not recorded: %+v", span)
	}
	computed := (span.EndTime - span.StartTime) * 1000
	if math.Abs(computed-span.LatencyMS) > 0.02 {
		t.Fatalf("latency %v does not match timestamps %v", span.LatencyMS, computed)
	}
}

func TestTraceEndSpanIdempotentPort(t *testing.T) {
	directory := t.TempDir()
	manager := trace.NewManager(directory, 7)
	ctx := manager.Start("task", nil)
	if len(ctx.Spans) == 0 {
		t.Fatal("no span")
	}
	manager.EndSpan(ctx, ctx.Spans[0], nil, nil)
	end := ctx.Spans[0].EndTime
	manager.EndSpan(ctx, ctx.Spans[0], nil, nil)
	if ctx.Spans[0].EndTime != end {
		t.Fatal("end time changed")
	}
	if spans := trace.ReadSpans(directory, 7); len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
}

func TestTraceManagerContextsIndependentPort(t *testing.T) {
	first := trace.NewManager("", 0)
	second := trace.NewManager("", 0)
	firstCtx := first.Start("first", nil)
	secondCtx := second.Start("second", nil)
	first.End(firstCtx)
	if len(secondCtx.Spans) != 1 || secondCtx.Spans[0].Name != "task" {
		t.Fatalf("second manager context affected: %+v", secondCtx.Spans)
	}
	if len(firstCtx.Spans) != 1 || len(secondCtx.Spans) != 1 {
		t.Fatalf("contexts not independent: %d %d", len(firstCtx.Spans), len(secondCtx.Spans))
	}
}

func TestTraceManagerWritesJSONLPort(t *testing.T) {
	directory := t.TempDir()
	manager := trace.NewManager(directory, 7)
	ctx := manager.Start("task", nil)
	span := manager.StartSpan(ctx, "my_op", map[string]any{"in": "data"})
	manager.EndSpan(ctx, span, nil, nil)
	manager.End(ctx)

	files, err := filepath.Glob(filepath.Join(directory, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("jsonl files %+v %v", files, err)
	}
	content, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(content), "task") || !strings.Contains(string(content), "my_op") {
		t.Fatalf("trace file missing spans: %s", content)
	}
	spans := trace.ReadSpans(directory, 0)
	names := map[string]bool{}
	for _, read := range spans {
		names[read.Name] = true
	}
	if !names["task"] || !names["my_op"] {
		t.Fatalf("read spans %+v", spans)
	}
}

func TestTraceSpanErrorMetadataPort(t *testing.T) {
	span := trace.Span{}
	span.MarkError(errors.New("boom"))
	if span.Metadata["status"] != "error" || span.Metadata["error"] != "boom" {
		t.Fatalf("metadata = %v", span.Metadata)
	}
}

func TestTraceTruncatePort(t *testing.T) {
	if text := trace.TruncateText("abcdef", 3); text != "abc" {
		t.Fatalf("truncate = %q", text)
	}
	if text := trace.TruncateText("abc", 0); text != "abc" {
		t.Fatalf("zero truncate = %q", text)
	}
}
