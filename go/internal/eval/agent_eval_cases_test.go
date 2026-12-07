package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentnexus/internal/trace"
)

func TestPercentileEdges(t *testing.T) {
	cases := []struct {
		name   string
		values []float64
		pct    int
		want   float64
	}{
		{"empty", nil, 50, 0},
		{"single", []float64{42}, 50, 42},
		{"median", []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 50, 6},
		{"p95", []float64{1, 2, 3, 4, 5}, 95, 5},
		{"p0", []float64{10, 20, 30}, 0, 10},
		{"p100", []float64{10, 20, 30}, 100, 30},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := percentile(testCase.values, testCase.pct); got != testCase.want {
				t.Fatalf("percentile(%v, %d) = %v, want %v", testCase.values, testCase.pct, got, testCase.want)
			}
		})
	}
}

func TestEvaluateAgentTraceCases(t *testing.T) {
	cases := []struct {
		name  string
		spans []trace.Span
		check func(*testing.T, TraceRecord)
	}{
		{
			name: "task only",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "hello"}},
			},
			check: func(t *testing.T, record TraceRecord) {
				if record.TaskPreview != "hello" || record.Steps != 0 || record.HadError || record.HadTruncation {
					t.Fatalf("record %+v", record)
				}
			},
		},
		{
			name: "llm totals and tools",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "hello"}},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{
					"status": "ok", "input_tokens": 10, "output_tokens": 20,
					"tools": []any{"search"},
				}, LatencyMS: 100},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{
					"status": "ok", "input_tokens": 5, "output_tokens": 10,
				}, LatencyMS: 50},
			},
			check: func(t *testing.T, record TraceRecord) {
				if record.Steps != 2 || record.InputTokens != 15 || record.OutputTokens != 30 {
					t.Fatalf("record %+v", record)
				}
				if record.TotalLatencyMS != 150 || record.ToolCallsTotal != 1 {
					t.Fatalf("record %+v", record)
				}
				if len(record.ToolCallsUnique) != 1 || record.ToolCallsUnique[0] != "search" {
					t.Fatalf("tools %+v", record.ToolCallsUnique)
				}
				if record.ToolCounts["search"] != 1 || !record.HadAnswer {
					t.Fatalf("record %+v", record)
				}
			},
		},
		{
			name: "error and truncation",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "hello"}},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{
					"status": "error", "truncated": true,
				}, LatencyMS: 50},
			},
			check: func(t *testing.T, record TraceRecord) {
				if !record.HadError || !record.HadTruncation {
					t.Fatalf("record %+v", record)
				}
			},
		},
		{
			name: "last llm still calling tools",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "hello"}},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{"tools": []any{"search"}}},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{"tools": []any{"read"}}},
			},
			check: func(t *testing.T, record TraceRecord) {
				if record.HadAnswer {
					t.Fatalf("record %+v", record)
				}
			},
		},
		{
			name: "multiple tools in one call",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "do it"}},
				{TraceID: "t", Name: "llm", Metadata: map[string]any{"tools": []any{"search", "read"}}},
			},
			check: func(t *testing.T, record TraceRecord) {
				if record.ToolCallsTotal != 2 || record.ToolCounts["search"] != 1 || record.ToolCounts["read"] != 1 {
					t.Fatalf("record %+v", record)
				}
				if len(record.ToolCallsUnique) != 2 {
					t.Fatalf("tools %+v", record.ToolCallsUnique)
				}
			},
		},
		{
			name: "tool errors counted",
			spans: []trace.Span{
				{TraceID: "t", Name: "task", Input: map[string]any{"task": "hello"}},
				{TraceID: "t", Name: "tool", Input: map[string]any{"tool_name": "file_read"}, Metadata: map[string]any{"status": "error"}},
			},
			check: func(t *testing.T, record TraceRecord) {
				if record.ToolErrorsByName["file_read"] != 1 {
					t.Fatalf("record %+v", record)
				}
			},
		},
		{
			name:  "no task and no llm",
			spans: []trace.Span{{TraceID: "t", Name: "tool"}},
			check: nil,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			record, ok := evaluateAgentTrace("t", testCase.spans)
			if testCase.check == nil {
				if ok {
					t.Fatalf("expected trace to be skipped: %+v", record)
				}
				return
			}
			if !ok {
				t.Fatal("trace skipped")
			}
			testCase.check(t, record)
		})
	}
}

func TestAggregateAgentRecords(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		report := aggregateAgentRecords(nil)
		if report.TotalTraces != 0 || report.AnswerRate != 0 || report.ToolSuccessRate != 0 {
			t.Fatalf("report %+v", report)
		}
		if !report.Passed {
			t.Fatalf("empty report should pass after port: %+v", report)
		}
	})
	t.Run("single", func(t *testing.T) {
		report := aggregateAgentRecords([]TraceRecord{{
			TraceID: "test", Steps: 2, InputTokens: 100, OutputTokens: 50,
			TotalLatencyMS: 200, HadAnswer: true, ToolCounts: map[string]int{"search": 1},
		}})
		if report.TotalTraces != 1 || report.AnswerRate != 1 || report.AvgSteps != 2 {
			t.Fatalf("report %+v", report)
		}
		if report.TotalInputTokens != 100 || report.TotalOutputTokens != 50 {
			t.Fatalf("report %+v", report)
		}
		if report.LatencyP50MS != 200 || report.AvgTraceLatencyMS != 200 || report.ToolSuccessRate != 1 {
			t.Fatalf("report %+v", report)
		}
	})
	t.Run("multiple", func(t *testing.T) {
		report := aggregateAgentRecords([]TraceRecord{
			{
				TraceID: "a", Steps: 1, InputTokens: 10, OutputTokens: 5,
				TotalLatencyMS: 100, HadAnswer: true, ToolCounts: map[string]int{"read": 1},
			},
			{
				TraceID: "b", Steps: 3, InputTokens: 20, OutputTokens: 15,
				TotalLatencyMS: 300, HadAnswer: false, HadError: true,
				ToolCounts: map[string]int{"search": 2},
			},
		})
		if report.TotalTraces != 2 || report.AnswerRate != 0.5 || report.AvgSteps != 2 {
			t.Fatalf("report %+v", report)
		}
		if report.TotalInputTokens != 30 || report.TotalOutputTokens != 20 {
			t.Fatalf("report %+v", report)
		}
		if len(report.FailedTraces) != 1 || report.FailedTraces[0].TraceID != "b" {
			t.Fatalf("failed %+v", report.FailedTraces)
		}
		read := report.ToolBreakdown["read"]
		search := report.ToolBreakdown["search"]
		if read["calls"] != 1 || read["errors"] != 0 || read["success_rate"] != 1.0 {
			t.Fatalf("read %+v", read)
		}
		if search["calls"] != 2 || search["errors"] != 0 || search["success_rate"] != 1.0 {
			t.Fatalf("search %+v", search)
		}
	})
	t.Run("latency percentiles", func(t *testing.T) {
		records := make([]TraceRecord, 100)
		for index := range records {
			records[index] = TraceRecord{
				TraceID: "trace", TotalLatencyMS: float64((index + 1) * 100), HadAnswer: true,
			}
		}
		report := aggregateAgentRecords(records)
		if report.LatencyP50MS != 5100 || report.LatencyP95MS != 9600 || report.LatencyP99MS != 10000 {
			t.Fatalf("percentiles %+v", report)
		}
		if report.AvgTraceLatencyMS != 5050 {
			t.Fatalf("avg %v", report.AvgTraceLatencyMS)
		}
	})
}

func TestEvaluateAgentTracesFromFiles(t *testing.T) {
	directory := t.TempDir()
	now := float64(time.Now().Unix())
	spans := []trace.Span{
		{TraceID: "t1", Name: "task", Input: map[string]any{"task": "first"}, StartTime: now},
		{TraceID: "t1", Name: "llm", Metadata: map[string]any{"status": "ok"}, StartTime: now + 1},
		{TraceID: "t2", Name: "task", Input: map[string]any{"task": "second"}, StartTime: now + 2},
		{TraceID: "t2", Name: "llm", Metadata: map[string]any{"status": "error"}, StartTime: now + 3},
	}
	file, err := os.Create(filepath.Join(directory, "2026-01-01.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, span := range spans {
		raw, _ := json.Marshal(span)
		file.Write(append(raw, '\n'))
	}
	file.Close()

	report := EvaluateAgentTraces(directory, 30, "")
	if report.TotalTraces != 2 || report.AnswerRate != 1 || report.ErrorRate != 0.5 {
		t.Fatalf("report %+v", report)
	}

	filtered := EvaluateAgentTraces(directory, 30, "t1")
	if filtered.TotalTraces != 1 || filtered.Traces[0].TraceID != "t1" {
		t.Fatalf("filtered %+v", filtered)
	}

	empty := EvaluateAgentTraces(t.TempDir(), 30, "")
	if empty.TotalTraces != 0 {
		t.Fatalf("empty %+v", empty)
	}
}

func TestEmbeddedSuitesReferenceExistingTasks(t *testing.T) {
	service := NewService(t.TempDir(), nil, nil)
	if validation := service.ValidateDataset(); validation["valid"] != true {
		t.Fatalf("dataset invalid: %v", validation["errors"])
	}
	suites := service.ListSuites()
	if len(suites) == 0 {
		t.Fatal("no suites embedded")
	}
	for _, suite := range service.suites {
		if len(suite.TaskIDs) == 0 {
			t.Fatalf("suite %s has no task ids", suite.Name)
		}
		for _, taskID := range suite.TaskIDs {
			if service.GetTask(taskID) == nil {
				t.Fatalf("suite %s references missing task %s", suite.Name, taskID)
			}
		}
	}
}
