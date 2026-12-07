package rag

import (
	_ "embed"
	"strings"
)

//go:embed assets/rag_query_rewrite.txt
var queryRewritePrompt string

//go:embed assets/rag_multi_query.txt
var multiQueryPrompt string

//go:embed assets/rag_hyde.txt
var hydePrompt string

type QueryCompleter interface {
	Complete(prompt string) (string, error)
}

func (s *Service) RewriteQuery(query string) string {
	if !s.EnableQueryRewrite || s.LLM == nil {
		return query
	}
	prompt := strings.ReplaceAll(queryRewritePrompt, "{query}", query)
	response, err := s.LLM.Complete(prompt)
	if err != nil {
		return query
	}
	response = strings.TrimSpace(response)
	if len([]rune(response)) < 2 {
		return query
	}
	return response
}

func (s *Service) ExpandQueries(query string) []string {
	rewritten := s.RewriteQuery(query)
	queries := []string{rewritten}
	if s.EnableMultiQuery && s.LLM != nil {
		count := s.RAGMultiQueryCount
		if count <= 0 {
			count = 3
		}
		prompt := strings.ReplaceAll(multiQueryPrompt, "{query}", query)
		prompt = strings.ReplaceAll(prompt, "{rewritten_query}", rewritten)
		prompt = strings.ReplaceAll(prompt, "{count}", itoaString(count))
		if response, err := s.LLM.Complete(prompt); err == nil {
			for _, line := range strings.Split(response, "\n") {
				normalized := strings.TrimSpace(line)
				normalized = strings.TrimLeft(normalized, "-0123456789.")
				normalized = strings.TrimSpace(normalized)
				if normalized != "" {
					queries = append(queries, normalized)
				}
			}
		}
	}
	result := dedupeQueries([]string{query})
	for _, value := range queries {
		result = dedupeQueries(append(result, value))
	}
	limit := s.RAGMultiQueryCount
	if limit < 1 {
		limit = 1
	}
	if len(result) > limit+1 {
		result = result[:limit+1]
	}
	return result
}

func (s *Service) GenerateHypotheticalDocument(query string) string {
	if !s.EnableHyDE || s.LLM == nil {
		return ""
	}
	if s.HyDEQuestionOnly && !looksLikeQuestion(query) {
		return ""
	}
	prompt := strings.ReplaceAll(hydePrompt, "{query}", query)
	response, err := s.LLM.Complete(prompt)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(response)
}

func dedupeQueries(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func looksLikeQuestion(query string) bool {
	normalized := strings.TrimSpace(query)
	if normalized == "" {
		return false
	}
	lowered := strings.ToLower(normalized)
	for _, token := range []string{
		"?", "？", "什么", "如何", "怎么", "怎样", "为何", "为什么", "是否", "哪种", "哪些", "谁",
		"when", "what", "why", "how",
	} {
		if strings.Contains(lowered, token) {
			return true
		}
	}
	return false
}

func itoaString(value int) string {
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
