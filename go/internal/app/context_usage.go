package app

import (
	"strings"
	"time"

	"agentnexus/internal/memory"
)

func (s *Session) ContextUsage(capacity int) map[string]any {
	snapshot, err := s.Version.Store.LatestSnapshot(s.ID)
	if err != nil || snapshot == nil {
		return nil
	}
	messages, _ := snapshot["messages"].([]any)
	categories := map[string]int{
		"system_prompt": 3, "tools": 0, "mcp": 0, "skills": 0,
		"memory": 0, "conversation": 0, "tool_results": 0,
	}
	hasImages := false
	skillContext := ""
	mcpContext := ""
	if s.Agent != nil {
		skillContext = s.Agent.SkillContext
		mcpContext = s.Agent.MCPContext
	}
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		role, _ := message["role"].(string)
		content, _ := message["content"].(string)
		if _, ok := message["content"].([]any); ok {
			hasImages = true
		}
		if role == "system" {
			remaining := content
			if skillContext != "" && strings.Contains(remaining, skillContext) {
				count := memory.CountTokens(skillContext)
				categories["skills"] += count
				remaining = strings.Replace(remaining, skillContext, "", 1)
			}
			if mcpContext != "" && strings.Contains(remaining, mcpContext) {
				count := memory.CountTokens(mcpContext)
				categories["mcp"] += count
				remaining = strings.Replace(remaining, mcpContext, "", 1)
			}
			categories["system_prompt"] += 4 + memory.CountTokens(remaining)
			continue
		}
		category := "conversation"
		if role == "tool" {
			category = "tool_results"
		}
		categories[category] += 4 + memory.CountTokens(content)
	}
	used := 0
	for _, value := range categories {
		used += value
	}
	free := capacity - used
	if free < 0 {
		free = 0
	}
	return map[string]any{
		"categories": categories, "used_tokens": used, "free_tokens": free,
		"estimated": true, "measured_at": float64(time.Now().UnixNano()) / 1e9,
		"has_images": hasImages,
	}
}
