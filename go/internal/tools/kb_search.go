package tools

import (
	"fmt"
	"strings"

	"agentnexus/internal/rag"
)

func (t *Toolkit) KBSearch(params map[string]any) (any, error) {
	if t.RAG == nil {
		return "[kb_search] 知识库不可用", nil
	}
	query, _ := params["query"].(string)
	namespace := t.Config.RAGDefaultNamespace
	if value, ok := params["namespace"].(string); ok && value != "" {
		namespace = value
	}
	topK := intParam(params, "top_k", 5)
	view := "section"
	if value, ok := params["view"].(string); ok && value != "" {
		view = value
	}
	filters := rag.MetadataFilters{
		SourceURI:    stringParam(params, "source"),
		Format:       stringParam(params, "file_format"),
		SectionTitle: stringParam(params, "section_title"),
		BlockType:    stringParam(params, "block_type"),
	}
	if page, ok := optionalInt(params, "page_number"); ok {
		filters.PageNumber = &page
	}
	if value, ok := params["has_code"].(bool); ok {
		filters.HasCode = &value
	}
	if value, ok := params["has_list"].(bool); ok {
		filters.HasList = &value
	}
	if depth, ok := optionalInt(params, "heading_depth"); ok {
		filters.HeadingDepth = &depth
	}
	results, err := t.RAG.Search(namespace, query, topK, filters, view)
	if err != nil {
		return fmt.Sprintf("[kb_search] 知识库检索失败: %v", err), nil
	}
	if len(results) == 0 {
		return "[kb_search] 未找到相关知识", nil
	}
	ranking := "混合检索（未使用重排模型）"
	lines := []string{fmt.Sprintf("知识库检索结果 (namespace=%s, %s):", namespace, ranking)}
	for _, result := range results {
		display := result.ContextText
		if strings.TrimSpace(display) == "" {
			display = result.Text
		}
		lines = append(lines, fmt.Sprintf("- %s score=%.2f\n  %s", result.Citation, result.Score, display))
	}
	return strings.Join(lines, "\n"), nil
}

func stringParam(params map[string]any, name string) string {
	value, _ := params[name].(string)
	return value
}
