package tools

import (
	"encoding/json"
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

func (t *Toolkit) MemorySearch(params map[string]any) (any, error) {
	query, _ := params["query"].(string)
	category, _ := params["category"].(string)
	if t.Memory == nil || t.Memory.LongTerm == nil {
		return "[memory_search] 长期记忆不可用", nil
	}
	migrated := ""
	if category != "" {
		migrated = categoryMigration[category]
		if migrated == "" {
			migrated = category
		}
	}
	results, err := t.Memory.LongTerm.SearchText(query, migrated, 5, 0.25)
	if err != nil {
		return fmt.Sprintf("[memory_search] 记忆检索失败: %v", err), nil
	}
	if category == "" && isEntityQuery(query) {
		hasFact := false
		for _, result := range results {
			categoryValue := stringValueFrom(result["category"])
			if categoryValue == "fact" || categoryValue == "entity_fact" {
				hasFact = true
			}
		}
		if !hasFact {
			facts, _ := t.Memory.LongTerm.SearchText(query, "fact", 3, 0.25)
			seen := map[string]bool{}
			merged := []map[string]any{}
			for _, result := range append(facts, results...) {
				id := fmt.Sprint(result["id"])
				if seen[id] {
					continue
				}
				seen[id] = true
				merged = append(merged, result)
			}
			results = merged
		}
	}
	if len(results) == 0 {
		return "[memory_search] 未找到相关记忆", nil
	}
	results = diversifyMemoryResults(results, 5)
	lines := []string{fmt.Sprintf("相关记忆 (查询: '%s'):", query)}
	for _, result := range results {
		score := floatValue(result["_score"])
		stars := "★☆☆"
		if score >= 0.7 {
			stars = "★★★"
		} else if score >= 0.5 {
			stars = "★★☆"
		}
		categoryValue := stringValueFrom(result["category"])
		if mapped := categoryMigration[categoryValue]; mapped != "" {
			categoryValue = mapped
		}
		content := truncateRunesTo(stringValueFrom(result["content"]), 800)
		lines = append(lines, fmt.Sprintf("- %s [%s] %s", stars, categoryValue, content))
		if context := memoryContext(result["metadata_json"]); context != "" {
			lines = append(lines, "    └ 来源: "+truncateRunesTo(context, 320))
		}
	}
	return strings.Join(lines, "\n"), nil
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

var entityQueryKeywords = []string{
	"名字", "姓名", "叫什么", "几岁", "多大", "哪里人", "在哪工作",
	"住在", "年龄", "生日", "电话", "邮箱", "地址", "职业", "学校",
	"哪个公司", "做什么工作", "什么职业", "哪个城市",
}

func isEntityQuery(query string) bool {
	for _, keyword := range entityQueryKeywords {
		if strings.Contains(query, keyword) {
			return true
		}
	}
	return false
}

func diversifyMemoryResults(results []map[string]any, limit int) []map[string]any {
	if len(results) <= limit {
		return results
	}
	byCategory := map[string][]map[string]any{}
	order := []string{}
	for _, result := range results {
		category := stringValueFrom(result["category"])
		if _, exists := byCategory[category]; !exists {
			order = append(order, category)
		}
		byCategory[category] = append(byCategory[category], result)
	}
	out := []map[string]any{}
	seen := map[any]struct{}{}
	for _, category := range order {
		if len(byCategory[category]) == 0 {
			continue
		}
		item := byCategory[category][0]
		out = append(out, item)
		seen[item["id"]] = struct{}{}
	}
	for _, result := range results {
		if _, exists := seen[result["id"]]; exists {
			continue
		}
		out = append(out, result)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func memoryContext(value any) string {
	text, ok := value.(string)
	if !ok || text == "" {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		return ""
	}
	if context, ok := data["context"].(string); ok {
		return context
	}
	return ""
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

func floatValue(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	default:
		return 0
	}
}

func stringValueFrom(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
