package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"agentnexus/internal/agent"
)

type reflectionPattern struct {
	Content    string  `json:"content"`
	Scope      string  `json:"scope"`
	Category   string  `json:"category"`
	Kind       string  `json:"kind"`
	Importance float64 `json:"importance"`
}

var reflectionJSONPattern = regexp.MustCompile(`(?s)\{.*\}`)

func (r *Runtime) ReflectMemory(days, maxMemories int) map[string]any {
	result := map[string]any{
		"patterns_found": 0, "patterns_saved": 0, "patterns_proposed": 0, "memories_reviewed": 0,
	}
	longTerm, err := r.LongTermMemory()
	if err != nil {
		result["error"] = err.Error()
		return result
	}
	memories, err := longTerm.RecentNoteMemories(days, maxMemories)
	if err != nil {
		result["error"] = err.Error()
		return result
	}
	result["memories_reviewed"] = len(memories)
	if len(memories) < 5 {
		result["reason"] = fmt.Sprintf("Not enough note memories (%d) to find patterns", len(memories))
		return result
	}
	lines := []string{}
	for index, memory := range memories {
		category, _ := memory["category"].(string)
		content, _ := memory["content"].(string)
		if len([]rune(content)) > 200 {
			content = string([]rune(content)[:200])
		}
		lines = append(lines, fmt.Sprintf("%d. [%s] %s", index+1, category, content))
	}
	prompt := "你是记忆整理助手。请分析以下近期记忆条目，归纳出值得长期保留的模式、反复出现的偏好、或重要结论。\n\n" +
		"记忆条目（按时间顺序）:\n" + strings.Join(lines, "\n") + "\n\n" +
		"请输出 JSON，格式如下:\n" +
		`{"patterns":[{"content":"独立完整的陈述句","scope":"user 或 project","category":"fact 或 preference","kind":"memo、decision 或 lesson","importance":0.0}]}` +
		"\n要求: 只归纳确实反复出现或有明确证据的模式；没有则返回空数组。"
	var response string
	var completeErr error
	if r.ReflectionLLM != nil {
		response, completeErr = r.ReflectionLLM(prompt)
	} else {
		client := agent.NewLLMClient(r.Settings())
		response, completeErr = client.Complete(prompt)
	}
	err = completeErr
	if err != nil {
		result["error"] = err.Error()
		return result
	}
	match := reflectionJSONPattern.FindString(response)
	if match == "" {
		result["error"] = "reflection response contained no JSON"
		return result
	}
	var document struct {
		Patterns []reflectionPattern `json:"patterns"`
	}
	if err := json.Unmarshal([]byte(match), &document); err != nil {
		result["error"] = err.Error()
		return result
	}
	sourceIDs := []int64{}
	for _, memory := range memories {
		if id, ok := memory["id"].(int64); ok {
			sourceIDs = append(sourceIDs, id)
		}
	}
	proposed := 0
	for _, pattern := range document.Patterns {
		content := strings.TrimSpace(pattern.Content)
		if len([]rune(content)) < 10 {
			continue
		}
		scope := pattern.Scope
		if scope != "project" {
			scope = "user"
		}
		category := pattern.Category
		if category != "preference" {
			category = "fact"
		}
		kind := pattern.Kind
		if kind != "decision" && kind != "lesson" {
			kind = "memo"
		}
		importance := pattern.Importance
		if importance < 0.7 {
			importance = 0.7
		}
		if importance > 0.95 {
			importance = 0.95
		}
		workspace := ""
		if scope == "project" {
			scope = "user"
		}
		pendingID, err := longTerm.AddPending(content, scope, workspace, kind, category, importance, "curator", sourceIDs)
		if err != nil || pendingID == 0 {
			continue
		}
		proposed++
	}
	result["patterns_found"] = len(document.Patterns)
	result["patterns_proposed"] = proposed
	return result
}
