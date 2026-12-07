package eval

import (
	"math"
	"sort"

	"agentnexus/internal/trace"
)

type TraceRecord struct {
	TraceID          string         `json:"trace_id"`
	TaskPreview      string         `json:"task_preview"`
	Steps            int            `json:"steps"`
	ToolCallsTotal   int            `json:"tool_calls_total"`
	ToolCallsUnique  []string       `json:"tool_calls_unique"`
	HadAnswer        bool           `json:"had_answer"`
	HadError         bool           `json:"had_error"`
	HadTruncation    bool           `json:"had_truncation"`
	InputTokens      int            `json:"input_tokens"`
	OutputTokens     int            `json:"output_tokens"`
	TotalLatencyMS   float64        `json:"total_latency_ms"`
	ToolCounts       map[string]int `json:"tool_counts"`
	ToolErrorsByName map[string]int `json:"tool_errors_by_name"`
}

type AgentReport struct {
	TotalTraces       int                       `json:"total_traces"`
	AnswerRate        float64                   `json:"answer_rate"`
	AvgSteps          float64                   `json:"avg_steps"`
	ToolSuccessRate   float64                   `json:"tool_success_rate"`
	TruncationRate    float64                   `json:"truncation_rate"`
	ErrorRate         float64                   `json:"error_rate"`
	TotalInputTokens  int                       `json:"total_input_tokens"`
	TotalOutputTokens int                       `json:"total_output_tokens"`
	AvgInputTokens    float64                   `json:"avg_input_tokens"`
	AvgOutputTokens   float64                   `json:"avg_output_tokens"`
	LatencyP50MS      float64                   `json:"latency_p50_ms"`
	LatencyP95MS      float64                   `json:"latency_p95_ms"`
	LatencyP99MS      float64                   `json:"latency_p99_ms"`
	AvgTraceLatencyMS float64                   `json:"avg_trace_latency_ms"`
	ToolBreakdown     map[string]map[string]any `json:"tool_breakdown"`
	Traces            []TraceRecord             `json:"traces"`
	FailedTraces      []TraceRecord             `json:"failed_traces"`
	Passed            bool                      `json:"passed"`
}

func EvaluateAgentTraces(tracesDir string, days int, traceID string) AgentReport {
	spans := trace.ReadSpans(tracesDir, days)
	byTrace := map[string][]trace.Span{}
	order := []string{}
	for _, span := range spans {
		if traceID != "" && span.TraceID != traceID {
			continue
		}
		if _, ok := byTrace[span.TraceID]; !ok {
			order = append(order, span.TraceID)
		}
		byTrace[span.TraceID] = append(byTrace[span.TraceID], span)
	}
	records := []TraceRecord{}
	for _, id := range order {
		if record, ok := evaluateAgentTrace(id, byTrace[id]); ok {
			records = append(records, record)
		}
	}
	return aggregateAgentRecords(records)
}

func evaluateAgentTrace(traceID string, spans []trace.Span) (TraceRecord, bool) {
	llmSpans := []trace.Span{}
	taskSpan := (*trace.Span)(nil)
	toolSpans := []trace.Span{}
	for index := range spans {
		span := &spans[index]
		switch span.Name {
		case "task":
			taskSpan = span
		case "llm":
			llmSpans = append(llmSpans, *span)
		case "tool":
			toolSpans = append(toolSpans, *span)
		}
	}
	if taskSpan == nil && len(llmSpans) == 0 {
		return TraceRecord{}, false
	}
	sort.Slice(llmSpans, func(i, j int) bool { return llmSpans[i].StartTime < llmSpans[j].StartTime })
	record := TraceRecord{
		TraceID: traceID, ToolCounts: map[string]int{}, ToolErrorsByName: map[string]int{},
		ToolCallsUnique: []string{},
	}
	if taskSpan != nil {
		if task, ok := taskSpan.Input["task"].(string); ok {
			record.TaskPreview = truncateRunes(task, 200)
		}
		if answer, ok := taskSpan.Output["answer"].(string); ok && answer != "" {
			record.HadAnswer = true
		}
		if status, ok := taskSpan.Metadata["status"].(string); ok && status == "error" {
			record.HadError = true
		}
	}
	record.Steps = len(llmSpans)
	seen := map[string]bool{}
	for _, span := range llmSpans {
		record.InputTokens += intMeta(span.Metadata, "input_tokens")
		record.OutputTokens += intMeta(span.Metadata, "output_tokens")
		record.TotalLatencyMS += span.LatencyMS
		if status, _ := span.Metadata["status"].(string); status == "error" {
			record.HadError = true
		}
		if truncated, _ := span.Metadata["truncated"].(bool); truncated {
			record.HadTruncation = true
		}
		if tools, ok := span.Metadata["tools"].([]any); ok {
			for _, item := range tools {
				name, _ := item.(string)
				if name == "" {
					continue
				}
				record.ToolCallsTotal++
				record.ToolCounts[name]++
				if !seen[name] {
					seen[name] = true
					record.ToolCallsUnique = append(record.ToolCallsUnique, name)
				}
			}
		}
	}
	for _, span := range toolSpans {
		name, _ := span.Input["tool_name"].(string)
		if name == "" {
			name, _ = span.Metadata["tool_name"].(string)
		}
		if name == "" {
			continue
		}
		status, _ := span.Metadata["status"].(string)
		if status == "error" {
			record.ToolErrorsByName[name]++
		}
	}
	if len(llmSpans) > 0 {
		last := llmSpans[len(llmSpans)-1]
		tools, _ := last.Metadata["tools"].([]any)
		record.HadAnswer = record.HadAnswer || len(tools) == 0
	}
	return record, true
}

func aggregateAgentRecords(records []TraceRecord) AgentReport {
	report := AgentReport{
		TotalTraces: len(records), ToolBreakdown: map[string]map[string]any{},
		Traces: records, FailedTraces: []TraceRecord{},
	}
	if len(records) == 0 {
		report.Passed = true
		return report
	}
	sort.Slice(records, func(i, j int) bool { return records[i].TotalLatencyMS > records[j].TotalLatencyMS })
	answerCount, truncationCount, errorCount, totalSteps, totalToolCalls := 0, 0, 0, 0, 0
	latencies := []float64{}
	toolCalls := map[string]int{}
	toolErrors := map[string]int{}
	for _, record := range records {
		totalSteps += record.Steps
		totalToolCalls += record.ToolCallsTotal
		report.TotalInputTokens += record.InputTokens
		report.TotalOutputTokens += record.OutputTokens
		if record.HadAnswer {
			answerCount++
		}
		if record.HadTruncation {
			truncationCount++
		}
		if record.HadError {
			errorCount++
			report.FailedTraces = append(report.FailedTraces, record)
		}
		for name, count := range record.ToolCounts {
			toolCalls[name] += count
		}
		for name, count := range record.ToolErrorsByName {
			toolErrors[name] += count
		}
		latencies = append(latencies, record.TotalLatencyMS)
	}
	report.AvgSteps = float64(totalSteps) / float64(len(records))
	report.AnswerRate = float64(answerCount) / float64(len(records))
	report.TruncationRate = float64(truncationCount) / float64(len(records))
	report.ErrorRate = float64(errorCount) / float64(len(records))
	report.AvgInputTokens = float64(report.TotalInputTokens) / float64(len(records))
	report.AvgOutputTokens = float64(report.TotalOutputTokens) / float64(len(records))
	totalToolErrors := 0
	for _, count := range toolErrors {
		totalToolErrors += count
	}
	if totalToolCalls > 0 {
		report.ToolSuccessRate = float64(totalToolCalls-totalToolErrors) / float64(totalToolCalls)
	} else {
		report.ToolSuccessRate = 1
	}
	sortedLatencies := append([]float64(nil), latencies...)
	sort.Float64s(sortedLatencies)
	if len(sortedLatencies) > 0 {
		sum := 0.0
		for _, value := range sortedLatencies {
			sum += value
		}
		report.AvgTraceLatencyMS = sum / float64(len(sortedLatencies))
		report.LatencyP50MS = percentile(sortedLatencies, 50)
		report.LatencyP95MS = percentile(sortedLatencies, 95)
		report.LatencyP99MS = percentile(sortedLatencies, 99)
	}
	for name, total := range toolCalls {
		errs := toolErrors[name]
		success := 1.0
		if total > 0 {
			success = float64(total-errs) / float64(total)
		}
		report.ToolBreakdown[name] = map[string]any{
			"calls": total, "errors": errs, "success_rate": success,
		}
	}
	report.Passed = report.AnswerRate >= 0.85 && report.ToolSuccessRate >= 0.80 &&
		report.TruncationRate < 0.10 && report.ErrorRate < 0.10
	return report
}

func percentile(sortedValues []float64, pct int) float64 {
	if len(sortedValues) == 0 {
		return 0
	}
	index := int(float64(len(sortedValues)) * float64(pct) / 100)
	if index >= len(sortedValues) {
		index = len(sortedValues) - 1
	}
	return math.Round(sortedValues[index]*10) / 10
}

func intMeta(metadata map[string]any, key string) int {
	switch value := metadata[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	case int64:
		return int(value)
	default:
		return 0
	}
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
