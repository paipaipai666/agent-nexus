package observability

import (
	"fmt"
	"strings"
)

type DriftSignalType string

const (
	DriftGoalDrift      DriftSignalType = "goal_drift"
	DriftSubtaskOverrun DriftSignalType = "subtask_overrun"
	DriftRepeatedSteps  DriftSignalType = "repeated_steps"
	DriftGoalRewrite    DriftSignalType = "goal_rewrite"
	DriftUnusedEvidence DriftSignalType = "unused_evidence"
)

type DriftSignal struct {
	SignalType DriftSignalType `json:"signal_type"`
	Severity   string          `json:"severity"`
	Detail     string          `json:"detail"`
	Evidence   map[string]any  `json:"evidence"`
	StepIndex  int             `json:"step_index"`
	Timestamp  float64         `json:"timestamp"`
}

type DriftReport struct {
	TraceID             string        `json:"trace_id"`
	Signals             []DriftSignal `json:"signals"`
	GoalRelevanceScores []float64     `json:"goal_relevance_scores"`
	RepeatedStepCount   int           `json:"repeated_step_count"`
	SubtaskOverrunCount int           `json:"subtask_overrun_count"`
	CheckedAtSteps      []int         `json:"checked_at_steps"`
}

func (r DriftReport) Passed() bool {
	for _, signal := range r.Signals {
		if signal.Severity == "critical" {
			return false
		}
	}
	return true
}

func (r DriftReport) WarningCount() int  { return countSeverity(r.Signals, "warning") }
func (r DriftReport) CriticalCount() int { return countSeverity(r.Signals, "critical") }

func countSeverity(signals []DriftSignal, severity string) int {
	count := 0
	for _, signal := range signals {
		if signal.Severity == severity {
			count++
		}
	}
	return count
}

var driftStopwords = map[string]bool{
	"的": true, "了": true, "是": true, "在": true, "和": true, "有": true, "为": true, "与": true,
	"a": true, "the": true, "is": true, "of": true, "to": true, "and": true,
}

func KeywordOverlap(first, second string) float64 {
	firstTokens := map[string]bool{}
	for _, token := range strings.Fields(strings.ToLower(first)) {
		if !driftStopwords[token] {
			firstTokens[token] = true
		}
	}
	secondTokens := map[string]bool{}
	for _, token := range strings.Fields(strings.ToLower(second)) {
		if !driftStopwords[token] {
			secondTokens[token] = true
		}
	}
	if len(firstTokens) == 0 || len(secondTokens) == 0 {
		return 0
	}
	intersection := 0
	union := map[string]bool{}
	for token := range firstTokens {
		union[token] = true
		if secondTokens[token] {
			intersection++
		}
	}
	for token := range secondTokens {
		union[token] = true
	}
	if len(union) == 0 {
		return 0
	}
	return float64(intersection) / float64(len(union))
}

type toolCallRecord struct {
	toolName   string
	paramsHash string
}

type DriftDetector struct {
	OriginalGoal string
	MaxSteps     int
	toolHistory  []toolCallRecord
	goalHistory  []string
	stepToolMap  map[int]string
	toolResults  []toolCallRecord
	report       DriftReport
}

const (
	driftRelevanceThreshold = 0.15
	driftRelevanceCritical  = 0.05
	driftRepeatedThreshold  = 3
	driftOverrunRatio       = 0.5
	driftRewriteThreshold   = 0.3
)

func NewDriftDetector(originalGoal string, maxSteps int) *DriftDetector {
	return &DriftDetector{
		OriginalGoal: originalGoal, MaxSteps: maxSteps,
		goalHistory: []string{originalGoal}, stepToolMap: map[int]string{},
	}
}

func (d *DriftDetector) Report() DriftReport { return d.report }

func (d *DriftDetector) RecordStep(stepIndex int, toolName, paramsHash, goal, toolResult string) {
	if toolName != "" {
		d.toolHistory = append(d.toolHistory, toolCallRecord{toolName, paramsHash})
		d.stepToolMap[stepIndex] = toolName
	}
	if goal != "" && len(d.goalHistory) > 0 && goal != d.goalHistory[len(d.goalHistory)-1] {
		d.goalHistory = append(d.goalHistory, goal)
	}
	if toolResult != "" && toolName != "" {
		if len(toolResult) > 500 {
			toolResult = toolResult[:500]
		}
		d.toolResults = append(d.toolResults, toolCallRecord{toolName, toolResult})
	}
}

func (d *DriftDetector) Check(stepIndex int, currentGoal string) []DriftSignal {
	signals := []DriftSignal{}
	signals = append(signals, d.checkGoalRelevance(stepIndex, currentGoal)...)
	signals = append(signals, d.checkRepeatedSteps(stepIndex)...)
	signals = append(signals, d.checkSubtaskOverrun(stepIndex)...)
	signals = append(signals, d.checkGoalRewrite(stepIndex, currentGoal)...)
	signals = append(signals, d.checkUnusedEvidence(stepIndex)...)
	d.report.Signals = append(d.report.Signals, signals...)
	d.report.CheckedAtSteps = append(d.report.CheckedAtSteps, stepIndex)
	return signals
}

func (d *DriftDetector) checkGoalRelevance(stepIndex int, currentGoal string) []DriftSignal {
	if currentGoal == "" {
		return nil
	}
	relevance := KeywordOverlap(d.OriginalGoal, currentGoal)
	d.report.GoalRelevanceScores = append(d.report.GoalRelevanceScores, relevance)
	if relevance >= driftRelevanceThreshold {
		return nil
	}
	severity := "warning"
	detail := "当前目标与原始目标相关度较低 (" + formatFloat(relevance) + ")"
	if relevance < driftRelevanceCritical {
		severity = "critical"
		detail = "当前目标与原始目标相关度极低 (" + formatFloat(relevance) + ")"
	}
	return []DriftSignal{{
		SignalType: DriftGoalDrift, Severity: severity, Detail: detail,
		Evidence: map[string]any{
			"original_goal": truncateText(d.OriginalGoal, 200),
			"current_goal":  truncateText(currentGoal, 200), "relevance_score": relevance,
		},
		StepIndex: stepIndex,
	}}
}

func (d *DriftDetector) checkRepeatedSteps(stepIndex int) []DriftSignal {
	if len(d.toolHistory) < driftRepeatedThreshold {
		return nil
	}
	recent := d.toolHistory[len(d.toolHistory)-driftRepeatedThreshold:]
	same := true
	for _, record := range recent[1:] {
		if record != recent[0] {
			same = false
			break
		}
	}
	if same {
		d.report.RepeatedStepCount++
		return []DriftSignal{{
			SignalType: DriftRepeatedSteps, Severity: "warning",
			Detail:    "连续 " + itoaInt(driftRepeatedThreshold) + " 次调用相同工具 '" + recent[0].toolName + "'",
			Evidence:  map[string]any{"tool_name": recent[0].toolName, "repeat_count": driftRepeatedThreshold},
			StepIndex: stepIndex,
		}}
	}
	window := d.toolHistory
	if len(window) > 10 {
		window = window[len(window)-10:]
	}
	counts := map[string]int{}
	for _, record := range window {
		counts[record.toolName]++
	}
	for name, count := range counts {
		if count >= 6 && len(window) >= 8 {
			return []DriftSignal{{
				SignalType: DriftRepeatedSteps, Severity: "warning",
				Detail:    "最近 " + itoaInt(len(window)) + " 步中 '" + name + "' 被调用 " + itoaInt(count) + " 次",
				Evidence:  map[string]any{"tool_name": name, "count": count, "window_size": len(window)},
				StepIndex: stepIndex,
			}}
		}
	}
	return nil
}

func (d *DriftDetector) checkSubtaskOverrun(stepIndex int) []DriftSignal {
	if d.MaxSteps <= 0 {
		return nil
	}
	ratio := float64(stepIndex) / float64(d.MaxSteps)
	if ratio <= driftOverrunRatio || stepIndex <= 3 {
		return nil
	}
	d.report.SubtaskOverrunCount++
	return []DriftSignal{{
		SignalType: DriftSubtaskOverrun, Severity: "warning",
		Detail:    "已用步骤 " + itoaInt(stepIndex) + "/" + itoaInt(d.MaxSteps) + "，超过预算阈值",
		Evidence:  map[string]any{"step_index": stepIndex, "max_steps": d.MaxSteps, "ratio": ratio},
		StepIndex: stepIndex,
	}}
}

func (d *DriftDetector) checkGoalRewrite(stepIndex int, currentGoal string) []DriftSignal {
	if currentGoal == "" || len(d.goalHistory) < 2 {
		return nil
	}
	similarity := KeywordOverlap(d.goalHistory[0], currentGoal)
	if similarity >= driftRewriteThreshold {
		return nil
	}
	return []DriftSignal{{
		SignalType: DriftGoalRewrite, Severity: "warning",
		Detail: "目标已被改写，与原始目标相似度仅 " + formatFloat(similarity),
		Evidence: map[string]any{
			"original_goal": truncateText(d.goalHistory[0], 200),
			"current_goal":  truncateText(currentGoal, 200), "similarity": similarity,
			"rewrite_count": len(d.goalHistory) - 1,
		},
		StepIndex: stepIndex,
	}}
}

var anomalyKeywords = []string{"异常", "错误", "失败", "超时", "error", "timeout", "failure"}

func (d *DriftDetector) checkUnusedEvidence(stepIndex int) []DriftSignal {
	if len(d.toolResults) < 2 {
		return nil
	}
	recent := d.toolResults
	if len(recent) > 3 {
		recent = recent[len(recent)-3:]
	}
	for _, result := range recent {
		lowered := strings.ToLower(result.paramsHash)
		found := []string{}
		for _, keyword := range anomalyKeywords {
			if strings.Contains(lowered, strings.ToLower(keyword)) {
				found = append(found, keyword)
			}
		}
		if len(found) == 0 {
			continue
		}
		recentCalls := d.toolHistory
		if len(recentCalls) > 2 {
			recentCalls = recentCalls[len(recentCalls)-2:]
		}
		paramsText := ""
		for _, call := range recentCalls {
			paramsText += " " + strings.ToLower(call.paramsHash)
		}
		referenced := false
		for _, keyword := range found {
			if strings.Contains(paramsText, strings.ToLower(keyword)) {
				referenced = true
				break
			}
		}
		if !referenced {
			return []DriftSignal{{
				SignalType: DriftUnusedEvidence, Severity: "warning",
				Detail: "工具 '" + result.toolName + "' 返回包含异常信号，但后续步骤未引用",
				Evidence: map[string]any{
					"tool_name": result.toolName, "anomaly_keywords": found,
					"result_preview": truncateText(result.paramsHash, 200),
				},
				StepIndex: stepIndex,
			}}
		}
	}
	return nil
}

func formatFloat(value float64) string {
	return fmt.Sprintf("%.2f", value)
}

func truncateText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func itoaInt(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
