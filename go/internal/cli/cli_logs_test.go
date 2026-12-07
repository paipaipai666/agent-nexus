package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/trace"
)

func nowSeconds() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

func traceSpan(traceID, spanID, parent, name string, start, latencyMS float64, metadata map[string]any) map[string]any {
	return map[string]any{
		"trace_id": traceID, "span_id": spanID, "parent_span_id": parent, "name": name,
		"start_time": start, "end_time": start + latencyMS/1000, "latency_ms": latencyMS,
		"metadata": metadata,
	}
}

func appendSpanFile(t *testing.T, dir, name string, spans ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir traces: %v", err)
	}
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open trace file: %v", err)
	}
	defer file.Close()
	for _, span := range spans {
		raw, err := json.Marshal(span)
		if err != nil {
			t.Fatalf("marshal span: %v", err)
		}
		if _, err := file.Write(append(raw, '\n')); err != nil {
			t.Fatalf("write span: %v", err)
		}
	}
}

func TestReadTraceSpansNoDir(t *testing.T) {
	spans := trace.ReadSpans(filepath.Join(t.TempDir(), "missing"), 7)
	if len(spans) != 0 {
		t.Fatalf("spans = %#v", spans)
	}
}

func TestReadTraceSpansReadsJSONL(t *testing.T) {
	dir := t.TempDir()
	now := nowSeconds()
	appendSpanFile(t, dir, "test.jsonl", traceSpan("t1", "s1", "", "task", now, 200,
		map[string]any{"model": "test", "input_tokens": 100, "output_tokens": 50, "status": "ok"}))
	spans := trace.ReadSpans(dir, 7)
	if len(spans) != 1 || spans[0].TraceID != "t1" {
		t.Fatalf("spans = %#v", spans)
	}
}

func TestReadTraceSpansFiltersByDays(t *testing.T) {
	dir := t.TempDir()
	now := nowSeconds()
	appendSpanFile(t, dir, "test.jsonl",
		traceSpan("old", "s_old", "", "old_task", now-14*86400, 100, map[string]any{"status": "ok"}),
		traceSpan("new", "s_new", "", "new_task", now, 100, map[string]any{"status": "ok"}))
	spans := trace.ReadSpans(dir, 7)
	if len(spans) != 1 || spans[0].TraceID != "new" {
		t.Fatalf("spans = %#v", spans)
	}
}

func TestReadTraceSpansMultipleFiles(t *testing.T) {
	dir := t.TempDir()
	now := nowSeconds()
	appendSpanFile(t, dir, "file_a.jsonl", traceSpan("t_a", "s_a", "", "a", now, 500, map[string]any{"status": "ok"}))
	appendSpanFile(t, dir, "file_b.jsonl", traceSpan("t_b", "s_b", "", "b", now, 300, map[string]any{"status": "ok"}))
	ids := map[string]bool{}
	for _, span := range trace.ReadSpans(dir, 7) {
		ids[span.TraceID] = true
	}
	if !ids["t_a"] || !ids["t_b"] {
		t.Fatalf("ids = %#v", ids)
	}
}

func TestReadTraceSpansSkipsBadLines(t *testing.T) {
	dir := t.TempDir()
	now := nowSeconds()
	okOne, _ := json.Marshal(traceSpan("ok1", "s1", "", "one", now, 10, nil))
	okTwo, _ := json.Marshal(traceSpan("ok2", "s2", "", "two", now, 10, nil))
	content := string(okOne) + "\nnot valid json\n" + string(okTwo) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "bad.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatalf("write traces: %v", err)
	}
	if spans := trace.ReadSpans(dir, 7); len(spans) != 2 {
		t.Fatalf("spans = %#v", spans)
	}
}

func TestReadTraceSpansEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "empty.jsonl"), nil, 0o644); err != nil {
		t.Fatalf("write traces: %v", err)
	}
	if spans := trace.ReadSpans(dir, 7); len(spans) != 0 {
		t.Fatalf("spans = %#v", spans)
	}
}

func TestLogsListNoData(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "logs", "list")
	if err != nil {
		t.Fatalf("logs list: %v", err)
	}
	if !strings.Contains(out, "No trace records") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestLogsListSingleTrace(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("tr-001", "sp-001", "", "task", now, 500,
			map[string]any{"model": "gpt-4", "input_tokens": 10, "output_tokens": 20, "status": "ok"}))
	out, err := runCLI(t, "logs", "list")
	if err != nil {
		t.Fatalf("logs list: %v", err)
	}
	if !strings.Contains(out, "tr-001") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestLogsListMultipleTraces(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	for index := range 3 {
		id := "tr-00" + strconv.Itoa(index)
		appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
			traceSpan(id, "sp-00"+strconv.Itoa(index), "", "task", now+float64(index), 500,
				map[string]any{"input_tokens": 10, "output_tokens": 5, "status": "ok"}))
	}
	out, err := runCLI(t, "logs", "list")
	if err != nil {
		t.Fatalf("logs list: %v", err)
	}
	for _, id := range []string{"tr-000", "tr-001", "tr-002"} {
		if !strings.Contains(out, id) {
			t.Fatalf("output missing %s:\n%s", id, out)
		}
	}
}

func TestLogsListErrorStatus(t *testing.T) {
	home := setHome(t)
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("err-tr", "err-sp", "", "failing", nowSeconds(), 1000,
			map[string]any{"input_tokens": 5, "output_tokens": 0, "status": "error"}))
	out, err := runCLI(t, "logs", "list")
	if err != nil {
		t.Fatalf("logs list: %v", err)
	}
	if !strings.Contains(out, "err-tr") || !strings.Contains(out, "✗") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestLogsViewNotFound(t *testing.T) {
	home := setHome(t)
	if err := os.MkdirAll(filepath.Join(home, "traces"), 0o755); err != nil {
		t.Fatalf("mkdir traces: %v", err)
	}
	out, err := runCLI(t, "logs", "view", "--trace-id", "nonexistent")
	if err != nil {
		t.Fatalf("logs view: %v", err)
	}
	if !strings.Contains(out, "Trace not found") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestLogsViewSingleSpan(t *testing.T) {
	home := setHome(t)
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("tr-001", "root", "", "root_span", nowSeconds(), 500,
			map[string]any{"model": "gpt-4", "input_tokens": 10, "output_tokens": 20, "status": "ok"}))
	out, err := runCLI(t, "logs", "view", "--trace-id", "tr-001")
	if err != nil {
		t.Fatalf("logs view: %v", err)
	}
	for _, needle := range []string{"root_span", "500.00ms", "gpt-4", "10+20 tok"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestLogsViewParentChildSpans(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	dir := filepath.Join(home, "traces")
	appendSpanFile(t, dir, "test.jsonl",
		traceSpan("tr-001", "root", "", "root_span", now, 500,
			map[string]any{"model": "gpt-4", "input_tokens": 10, "output_tokens": 20, "status": "ok"}),
		traceSpan("tr-001", "child", "root", "child_span", now+0.1, 200,
			map[string]any{"model": "gpt-4", "input_tokens": 5, "output_tokens": 10, "status": "ok"}))
	out, err := runCLI(t, "logs", "view", "--trace-id", "tr-001")
	if err != nil {
		t.Fatalf("logs view: %v", err)
	}
	if !strings.Contains(out, "root_span") || !strings.Contains(out, "child_span") {
		t.Fatalf("unexpected output:\n%s", out)
	}
	if !strings.Contains(out, "\n  child_span") {
		t.Fatalf("child not nested:\n%s", out)
	}
}

func TestStatsNoData(t *testing.T) {
	home := setHome(t)
	if err := os.MkdirAll(filepath.Join(home, "traces"), 0o755); err != nil {
		t.Fatalf("mkdir traces: %v", err)
	}
	out, err := runCLI(t, "stats")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if !strings.Contains(out, "No task data") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestStatsCustomDays(t *testing.T) {
	home := setHome(t)
	if err := os.MkdirAll(filepath.Join(home, "traces"), 0o755); err != nil {
		t.Fatalf("mkdir traces: %v", err)
	}
	out, err := runCLI(t, "stats", "--days", "30")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if !strings.Contains(out, "30") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestStatsWithData(t *testing.T) {
	home := setHome(t)
	now := nowSeconds()
	appendSpanFile(t, filepath.Join(home, "traces"), "test.jsonl",
		traceSpan("tr-001", "sp-001", "", "task", now-10, 100,
			map[string]any{"model": "deepseek-v4-flash", "input_tokens": 100, "output_tokens": 50, "status": "ok"}),
		traceSpan("tr-001", "sp-002", "sp-001", "llm", now-5, 50,
			map[string]any{"input_tokens": 100, "output_tokens": 50, "status": "ok"}),
		traceSpan("tr-001", "sp-003", "sp-001", "tool", now-1, 10,
			map[string]any{"status": "error"}))
	out, err := runCLI(t, "stats")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	for _, needle := range []string{
		"Total tasks: 1",
		"Total tokens: input 100 / output 50",
		"Total cost: CNY 0.0025",
		"Tool calls: 1 total, 1 errors (100.0% failure rate)",
	} {
		if !strings.Contains(out, needle) {
			t.Fatalf("output missing %q:\n%s", needle, out)
		}
	}
}

func TestAuditEmpty(t *testing.T) {
	setHome(t)
	out, err := runCLI(t, "audit")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if !strings.Contains(out, "No audit records") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}
