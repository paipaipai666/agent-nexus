package tools

import (
	"fmt"
	"strings"
)

var validMemoryCategories = map[string]struct{}{
	"fact": {}, "preference": {}, "note": {}, "user_preference": {}, "entity_fact": {},
	"conclusion": {}, "task_progress": {}, "error_pattern": {}, "tool_preference": {},
}

var categoryMigration = map[string]string{
	"entity_fact": "fact", "conclusion": "fact", "user_preference": "preference",
	"tool_preference": "preference", "task_progress": "note", "error_pattern": "note",
	"conversation": "note",
}

func (t *Toolkit) MemorySave(params map[string]any) (any, error) {
	content, _ := params["content"].(string)
	if len([]rune(strings.TrimSpace(content))) < 5 {
		return "[memory_save] 内容太短，至少需要5个字符", nil
	}
	scope := "user"
	if value, ok := params["scope"].(string); ok && value != "" {
		scope = value
	}
	if scope == "project" {
		if t.Memory == nil || t.Memory.Project == nil {
			return "[memory_save] 项目记忆不可用", nil
		}
		kind := "memo"
		if value, ok := params["kind"].(string); ok && value != "" {
			kind = value
		}
		if kind != "memo" && kind != "decision" && kind != "lesson" && kind != "log" {
			return fmt.Sprintf("[memory_save] 无效 kind '%s'，有效值: memo, decision, lesson, log", kind), nil
		}
		tags, _ := params["tags"].(string)
		if kind == "log" {
			t.Memory.Project.LogWork(strings.TrimSpace(content), "")
		} else {
			if _, err := t.Memory.Project.AddEntry(kind, strings.TrimSpace(content), tags); err != nil {
				return fmt.Sprintf("[memory_save] 项目记忆写入失败: %v", err), nil
			}
		}
		return fmt.Sprintf("[memory_save] 已保存到项目记忆 [%s] %s", kind, truncateRunesTo(strings.TrimSpace(content), 100)), nil
	}
	if scope != "user" {
		return fmt.Sprintf("[memory_save] 无效 scope '%s'，有效值: user, project", scope), nil
	}
	category := "fact"
	if value, ok := params["category"].(string); ok && value != "" {
		category = value
	}
	if _, ok := validMemoryCategories[category]; !ok {
		return fmt.Sprintf("[memory_save] 无效分类 '%s'，有效值: fact, preference, note", category), nil
	}
	if migrated, ok := categoryMigration[category]; ok {
		category = migrated
	}
	importance := 0.85
	if value, ok := optionalFloat(params, "importance"); ok {
		importance = value
	}
	if importance < 0 {
		importance = 0
	}
	if importance > 1 {
		importance = 1
	}
	context := ""
	if value, ok := params["context"].(string); ok {
		context = strings.TrimSpace(value)
	}
	if t.Memory == nil || t.Memory.LongTerm == nil {
		return "[memory_save] 长期记忆不可用", nil
	}
	metadata := map[string]any{}
	if context != "" {
		metadata["context"] = context
	}
	if _, err := t.Memory.LongTerm.SaveText("agent_written", strings.TrimSpace(content), category, importance, metadata); err != nil {
		return fmt.Sprintf("[memory_save] 长期记忆写入失败: %v", err), nil
	}
	return fmt.Sprintf("[memory_save] 已保存 [%s] %s", category, truncateRunesTo(strings.TrimSpace(content), 100)), nil
}

func (t *Toolkit) MemoryProjectStatus(map[string]any) (any, error) {
	if t.Memory == nil || t.Memory.Project == nil {
		return "[memory_project_status] 项目记忆不可用", nil
	}
	context := t.Memory.Project.FormatContext()
	if context == "" {
		return fmt.Sprintf("[memory_project_status] 项目记忆为空 (%s)", t.Memory.Project.Root), nil
	}
	return context, nil
}

func optionalFloat(params map[string]any, name string) (float64, bool) {
	value, exists := params[name]
	if !exists {
		return 0, false
	}
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func truncateRunesTo(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}
