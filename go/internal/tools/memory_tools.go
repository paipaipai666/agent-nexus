package tools

import (
	"fmt"
	"strings"

	"agentnexus/internal/memory"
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
	if t.Memory != nil && !t.Memory.CanWrite() {
		return "[memory_save] 当前会话已暂停记忆写入", nil
	}
	content, _ := params["content"].(string)
	content = strings.TrimSpace(content)
	category, _ := params["category"].(string)
	if migrated, ok := categoryMigration[category]; ok {
		category = migrated
	}
	if content == "" || (category != "preference" && len([]rune(content)) < 5) {
		return "[memory_save] 内容太短，至少需要5个字符", nil
	}
	content = memory.MaskText(content)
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
			if err := t.Memory.Project.LogWork(content, ""); err != nil {
				return nil, fmt.Errorf("[memory_save] 工作日志写入失败: %w", err)
			}
		} else {
			if t.Memory.LongTerm == nil {
				return "[memory_save] 长期记忆不可用", nil
			}
			id, err := t.Memory.LongTerm.ProposeProject(content, t.Memory.Workspace, kind, tags, t.Memory.SessionID)
			if err != nil {
				return nil, err
			}
			if id == 0 {
				return "[memory_save] 项目记忆已在待确认列表中", nil
			}
			return fmt.Sprintf("[memory_save] 项目记忆 #%d 待用户确认，尚未写入共享文件", id), nil
		}
		return fmt.Sprintf("[memory_save] 已保存到项目记忆 [%s] %s", kind, truncateRunesTo(strings.TrimSpace(content), 100)), nil
	}
	if scope != "user" && scope != "workspace" {
		return fmt.Sprintf("[memory_save] 无效 scope '%s'，有效值: user, workspace, project", scope), nil
	}
	if category == "" {
		category = "fact"
	}
	if _, ok := validMemoryCategories[category]; !ok {
		return fmt.Sprintf("[memory_save] 无效分类 '%s'，有效值: fact, preference, note", category), nil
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
	metadata := map[string]any{"scope": scope}
	if runID := t.Memory.RunID(); runID != "" {
		metadata["run_id"] = runID
	}
	if context != "" {
		metadata["context"] = memory.MaskText(context)
	}
	id, err := t.Memory.LongTerm.SaveText(t.Memory.SessionID, content, category, importance, metadata)
	if err != nil {
		return fmt.Sprintf("[memory_save] 长期记忆写入失败: %v", err), nil
	}
	if category == "preference" && t.Memory.Preferences != nil {
		key, _ := params["key"].(string)
		if key == "" {
			key = fmt.Sprintf("preference.%d", id)
		}
		pending, err := t.Memory.Preferences.Propose(scope, key, id)
		if err != nil {
			return fmt.Sprintf("[memory_save] 已记录，未生效：%v", err), nil
		}
		if pending == 0 {
			return "[memory_save] 偏好已在待确认列表中，未生效", nil
		}
		return fmt.Sprintf("[memory_save] 偏好 #%d 待用户确认后生效", pending), nil
	}
	return fmt.Sprintf("[memory_save] 已保存 [%s] %s", category, truncateRunesTo(content, 100)), nil
}

func (t *Toolkit) MemoryProjectStatus(map[string]any) (any, error) {
	if t.Memory == nil || t.Memory.Project == nil {
		return "[memory_project_status] 项目记忆不可用", nil
	}
	if !t.Memory.CanRead() {
		return "[memory_project_status] 当前会话已暂停记忆读取", nil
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
