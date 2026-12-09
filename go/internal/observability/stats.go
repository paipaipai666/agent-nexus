package observability

import (
	"sort"
	"time"

	"agentnexus/internal/trace"
)

func ComputeStats(tracesDir string, days int) map[string]any {
	spans := trace.ReadSpans(tracesDir, days)
	totalTasks := 0
	successes := 0
	inputTokens, outputTokens := 0, 0
	toolCalls, toolErrors := 0, 0
	cacheHit, cacheMiss := 0, 0
	latencies := []float64{}
	contextLengths := []int{}
	byModel := map[string]map[string]any{}
	byDate := map[string]map[string]map[string]any{}
	for _, span := range spans {
		switch span.Name {
		case "task":
			totalTasks++
			latencies = append(latencies, span.LatencyMS)
			if status, _ := span.Metadata["status"].(string); status != "error" {
				successes++
			}
		case "llm":
			model, _ := span.Metadata["model"].(string)
			if model == "" {
				model = "(unknown)"
			}
			input := int(intValue(span.Metadata["input_tokens"]))
			output := int(intValue(span.Metadata["output_tokens"]))
			cost := (float64(input)*10 + float64(output)*30) / 1e6
			entry := byModel[model]
			if entry == nil {
				entry = map[string]any{"tasks": 0, "input_tokens": 0, "output_tokens": 0, "cost_cny": 0.0}
				byModel[model] = entry
			}
			entry["tasks"] = entry["tasks"].(int) + 1
			inputTokens += input
			outputTokens += output
			entry["input_tokens"] = entry["input_tokens"].(int) + input
			entry["output_tokens"] = entry["output_tokens"].(int) + output
			entry["cost_cny"] = entry["cost_cny"].(float64) + cost
			if context := intValue(span.Metadata["context_length"]); context > 0 {
				contextLengths = append(contextLengths, context)
			}
			date := time.Unix(0, int64(span.StartTime*1e9)).Format("2006-01-02")
			dateEntry := byDate[date]
			if dateEntry == nil {
				dateEntry = map[string]map[string]any{}
				byDate[date] = dateEntry
			}
			modelEntry := dateEntry[model]
			if modelEntry == nil {
				modelEntry = map[string]any{"input": 0, "output": 0, "cost_cny": 0.0}
				dateEntry[model] = modelEntry
			}
			modelEntry["input"] = modelEntry["input"].(int) + input
			modelEntry["output"] = modelEntry["output"].(int) + output
			modelEntry["cost_cny"] = modelEntry["cost_cny"].(float64) + cost
		case "tool":
			toolCalls++
			if status, _ := span.Metadata["status"].(string); status == "error" {
				toolErrors++
			}
		}
		if hit := intValue(span.Metadata["cache_hit_tokens"]); hit > 0 {
			cacheHit += hit
		}
		if miss := intValue(span.Metadata["cache_miss_tokens"]); miss > 0 {
			cacheMiss += miss
		}
	}
	sort.Float64s(latencies)
	avgLatency := 0.0
	maxLatency := 0.0
	p95 := 0.0
	p99 := 0.0
	if len(latencies) > 0 {
		total := 0.0
		for _, value := range latencies {
			total += value
		}
		avgLatency = total / float64(len(latencies))
		maxLatency = latencies[len(latencies)-1]
		p95 = percentile(latencies, 0.95)
		p99 = percentile(latencies, 0.99)
	}
	totalCost := (float64(inputTokens)*10 + float64(outputTokens)*30) / 1e6
	successRate := 0.0
	if totalTasks > 0 {
		successRate = float64(successes) / float64(totalTasks)
	}
	failureRate := 0.0
	if toolCalls > 0 {
		failureRate = float64(toolErrors) / float64(toolCalls)
	}
	cacheRate := 0.0
	if cacheHit+cacheMiss > 0 {
		cacheRate = float64(cacheHit) / float64(cacheHit+cacheMiss)
	}
	avgContext, maxContext := 0, 0
	if len(contextLengths) > 0 {
		total := 0
		for _, value := range contextLengths {
			total += value
			if value > maxContext {
				maxContext = value
			}
		}
		avgContext = total / len(contextLengths)
	}
	return map[string]any{
		"total_tasks": totalTasks, "task_success_count": successes, "task_success_rate": successRate,
		"avg_retries": 0, "total_input_tokens": inputTokens, "total_output_tokens": outputTokens,
		"total_cost_cny": totalCost, "cost_per_query": totalCost / float64(maxInt(totalTasks, 1)),
		"avg_latency_ms": avgLatency, "p95_latency_ms": p95, "p99_latency_ms": p99, "max_latency_ms": maxLatency,
		"tool_total_count": toolCalls, "tool_error_count": toolErrors, "tool_failure_rate": failureRate,
		"avg_context_length": avgContext, "max_context_length": maxContext,
		"total_cache_hit_tokens": cacheHit, "total_cache_miss_tokens": cacheMiss,
		"cache_hit_rate": cacheRate, "cache_saved_cost_cny": float64(cacheHit) * 10 / 1e6,
		"by_model": byModel, "by_date": byDate,
	}
}

func percentile(sorted []float64, ratio float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	index := int(float64(len(sorted)) * ratio)
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
