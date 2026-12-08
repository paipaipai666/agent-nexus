package memory

import "strings"

const (
	projectionTruncationThreshold = 1000
	projectionTruncationKept      = 500
	microcompactThreshold         = 2000
	projectionImportanceProtect   = 0.7
)

type ImportanceFunc func(message map[string]any, index, total int) float64
type ToolMessageParser func(content string) (string, string)
type RecoverableToolFunc func(toolName string) bool

func ProjectMild(messages []map[string]any, importance ImportanceFunc) []map[string]any {
	total := len(messages)
	keepRecent := total
	if keepRecent > 4 {
		keepRecent = 4
	}
	projected := make([]map[string]any, 0, total)
	for index, message := range messages {
		if index >= total-keepRecent {
			projected = append(projected, cloneMessage(message))
			continue
		}
		if importance != nil && importance(message, index, total) >= projectionImportanceProtect {
			projected = append(projected, cloneMessage(message))
			continue
		}
		content, _ := message["content"].(string)
		role, _ := message["role"].(string)
		if (role == "assistant" || role == "tool") && len(content) > projectionTruncationThreshold {
			copy := cloneMessage(message)
			copy["content"] = truncateProjectionText(content)
			projected = append(projected, copy)
		} else {
			projected = append(projected, cloneMessage(message))
		}
	}
	return projected
}

func ProjectAggressive(messages []map[string]any, parseTool ToolMessageParser, recoverable RecoverableToolFunc) []map[string]any {
	keepRecent := len(messages)
	if keepRecent > 3 {
		keepRecent = 3
	}
	projected := make([]map[string]any, 0, len(messages)+1)
	boundaryInserted := false
	for index, message := range messages {
		isRecent := index >= len(messages)-keepRecent
		role, _ := message["role"].(string)
		if isRecent {
			if !boundaryInserted && len(projected) > 0 {
				projected = append(projected, map[string]any{
					"role": "system", "content": "[上下文投影] 此标记之前的对话已被投影压缩。",
				})
				boundaryInserted = true
			}
			projected = append(projected, cloneMessage(message))
			continue
		}
		if role == "tool" {
			content, _ := message["content"].(string)
			toolName := ""
			if parseTool != nil {
				toolName, _ = parseTool(content)
			}
			if recoverable != nil && recoverable(toolName) {
				copy := cloneMessage(message)
				copy["content"] = "[工具结果已投影清除] 工具: " + toolName
				projected = append(projected, copy)
			} else {
				projected = append(projected, cloneMessage(message))
			}
		} else if role == "assistant" {
			copy := cloneMessage(message)
			content, _ := message["content"].(string)
			if len(content) > projectionTruncationThreshold {
				copy["content"] = truncateProjectionText(content)
			}
			projected = append(projected, copy)
		} else {
			projected = append(projected, cloneMessage(message))
		}
	}
	if !boundaryInserted {
		projected = append([]map[string]any{{
			"role": "system", "content": "[上下文投影] 对话上下文已通过读时投影压缩。",
		}}, projected...)
	}
	return projected
}

func BuildProjection(messages []map[string]any, tokenCount, ctxMax int, parseTool ToolMessageParser, recoverable RecoverableToolFunc, importance ImportanceFunc) []map[string]any {
	if ctxMax < 1 {
		ctxMax = 1
	}
	ratio := float64(tokenCount) / float64(ctxMax)
	if ratio < 0.90 {
		return messages
	}
	if ratio < 0.95 {
		return ProjectMild(messages, importance)
	}
	return ProjectAggressive(messages, parseTool, recoverable)
}

func MicrocompactMessages(messages []map[string]any, parseTool ToolMessageParser, recoverable RecoverableToolFunc, importance ImportanceFunc) ([]map[string]any, bool) {
	compacted := make([]map[string]any, len(messages))
	for index, message := range messages {
		compacted[index] = cloneMessage(message)
	}
	recoverableIndices := []int{}
	for index, message := range compacted {
		if message["role"] != "tool" {
			continue
		}
		content, _ := message["content"].(string)
		toolName := ""
		if parseTool != nil {
			toolName, _ = parseTool(content)
		}
		if recoverable != nil && recoverable(toolName) {
			recoverableIndices = append(recoverableIndices, index)
		}
	}
	keepLast := 5
	skip := map[int]bool{}
	if len(recoverableIndices) > keepLast {
		for _, index := range recoverableIndices[len(recoverableIndices)-keepLast:] {
			skip[index] = true
		}
	} else {
		for _, index := range recoverableIndices {
			skip[index] = true
		}
	}
	cleaned := false
	for _, index := range recoverableIndices {
		if skip[index] {
			continue
		}
		if importance != nil && importance(compacted[index], index, len(compacted)) >= projectionImportanceProtect {
			continue
		}
		content, _ := compacted[index]["content"].(string)
		toolName := ""
		if parseTool != nil {
			toolName, _ = parseTool(content)
		}
		cleaned = true
		compacted[index]["content"] = "[工具结果已微压缩] 工具: " + toolName
	}
	return compacted, cleaned
}

func cloneMessage(message map[string]any) map[string]any {
	copy := make(map[string]any, len(message))
	for key, value := range message {
		copy[key] = value
	}
	return copy
}

func truncateProjectionText(content string) string {
	if len(content) <= projectionTruncationThreshold {
		return content
	}
	return content[:projectionTruncationKept] + "\n...[投影截断]...\n" + content[len(content)-projectionTruncationKept:]
}

func ParseTaggedToolMessage(content string) (string, string) {
	trimmed := strings.TrimSpace(content)
	if name, rest, ok := parseBracketToolMessage(trimmed); ok {
		return name, rest
	}
	if index := strings.Index(trimmed, ":"); index > 0 {
		return strings.TrimSpace(trimmed[:index]), strings.TrimSpace(trimmed[index+1:])
	}
	return "", trimmed
}

func parseBracketToolMessage(content string) (string, string, bool) {
	if !strings.HasPrefix(content, "[") {
		return "", content, false
	}
	end := strings.Index(content, "]")
	if end <= 1 {
		return "", content, false
	}
	name := strings.TrimSpace(content[1:end])
	if name == "" {
		return "", content, false
	}
	return name, strings.TrimSpace(content[end+1:]), true
}
