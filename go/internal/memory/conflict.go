package memory

import (
	"strings"

	"agentnexus/internal/pii"
)

const conflictPrompt = `判断以下两条记忆是否矛盾（信息冲突、互相排斥）。只回答 "矛盾" 或 "不矛盾"。

判断要点：
- 如果两条记忆的结论互相排斥，且属于同一场景/同一维度，回答 "矛盾"。
- 如果结论看似相反，但 context 表明它们来自不同场景（例如不同任务、不同上下文下的偏好），它们可以并存，回答 "不矛盾"。
- context 缺失时，仅依据结论判断。

已有记忆: {old}
已有记忆来源: {old_context}
新记忆: {new}
新记忆来源: {new_context}
判断:`

func CheckConflict(llm Completer, oldContent, newContent, oldContext, newContext string) bool {
	if llm == nil {
		return false
	}
	if oldContext == "" {
		oldContext = "（无）"
	}
	if newContext == "" {
		newContext = "（无）"
	}
	prompt := strings.ReplaceAll(conflictPrompt, "{old}", oldContent)
	prompt = strings.ReplaceAll(prompt, "{old_context}", oldContext)
	prompt = strings.ReplaceAll(prompt, "{new}", newContent)
	prompt = strings.ReplaceAll(prompt, "{new_context}", newContext)
	response, err := llm.Complete(prompt)
	if err != nil {
		return false
	}
	return strings.TrimSpace(response) == "矛盾"
}

func ExtractAndSaveMemories(llm Completer, longTerm *LongTerm, sessionID, question, answer string, cancelled func() bool) int {
	if llm == nil || longTerm == nil {
		return 0
	}
	prompt := strings.ReplaceAll(extractPrompt, "{question}", question)
	prompt = strings.ReplaceAll(prompt, "{answer}", answer)
	response, err := llm.Complete(prompt)
	if err != nil || strings.TrimSpace(response) == "" {
		return 0
	}
	return SaveExtractedMemories(parseMemoryPayload(response), longTerm, sessionID, cancelled)
}

func SaveExtractedMemories(data map[string]any, longTerm *LongTerm, sessionID string, cancelled func() bool) int {
	return saveExtractedForTurn(data, longTerm, sessionID, "", cancelled)
}

func saveExtractedForTurn(data map[string]any, longTerm *LongTerm, sessionID, runID string, cancelled func() bool) int {
	if longTerm == nil {
		return 0
	}
	saved := 0
	for _, item := range iterMemoryItems(data) {
		if cancelled != nil && cancelled() {
			return saved
		}
		content := item.content
		metadata := item.metadata
		if pii.Contains(content) {
			content = pii.Mask(content)
		}
		if metadata != nil {
			if context, ok := metadata["context"].(string); ok && pii.Contains(context) {
				metadata = map[string]any{"context": pii.Mask(context)}
			}
		}
		if runID != "" {
			metadata = metadataOrEmpty(metadata)
			metadata["run_id"] = runID
		}
		if _, err := longTerm.SaveText(sessionID, content, item.category, item.importance, metadata); err == nil {
			saved++
		}
	}
	return saved
}
