package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type webClient struct {
	mu    sync.Mutex
	cache map[string]cachedWeb
}

type cachedWeb struct {
	at   time.Time
	data any
}

var sharedWebClient = &webClient{cache: map[string]cachedWeb{}}

func (c *webClient) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[key]
	if !ok || time.Since(entry.at) > 5*time.Minute {
		delete(c.cache, key)
		return nil, false
	}
	return entry.data, true
}

func (c *webClient) set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) > 128 {
		for existing := range c.cache {
			delete(c.cache, existing)
			if len(c.cache) <= 100 {
				break
			}
		}
	}
	c.cache[key] = cachedWeb{at: time.Now(), data: value}
}

func (t *Toolkit) webAvailability() error {
	if strings.TrimSpace(t.Config.TavilyAPIKey) == "" {
		return ToolError{Code: ToolUnsupported, Message: "Tavily unavailable: tavily_api_key is not configured", Suggestion: "web_search 和 web_fetch 共用 Tavily，请改用其他已配置的来源或加载相关技能"}
	}
	return nil
}

func requestWeb(endpoint string, payload map[string]any, timeout time.Duration, document any) (string, any, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	key := fmt.Sprintf("%s:%x", endpoint, sha256.Sum256(raw))
	if cached, ok := sharedWebClient.get(key); ok {
		return key, cached, nil
	}
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Post("https://api.tavily.com/"+endpoint, "application/json", bytes.NewReader(raw))
	if err != nil {
		return "", nil, ToolError{Code: ToolExecutionFailed, Message: "Tavily connection failed", Retryable: true}
	}
	defer response.Body.Close()
	if status := response.StatusCode; status >= 300 {
		code := ToolExecutionFailed
		if status == 429 {
			code = ToolRateLimited
		}
		return "", nil, ToolError{Code: code, Message: fmt.Sprintf("Tavily HTTP %d", status), Retryable: status == 429 || status == 408 || status >= 500}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil || json.Unmarshal(body, document) != nil {
		return "", nil, ToolError{Code: ToolExecutionFailed, Message: "Tavily invalid response"}
	}
	return key, nil, nil
}

func (t *Toolkit) WebSearch(params map[string]any) (any, error) {
	query, _ := params["query"].(string)
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("query is required")
	}
	if err := t.webAvailability(); err != nil {
		return nil, err
	}
	apiKey := t.Config.TavilyAPIKey
	maxResults, _ := optionalInt(params, "max_results")
	if maxResults <= 0 {
		maxResults = 5
	}
	payload := map[string]any{
		"api_key": apiKey, "query": query, "max_results": maxResults,
		"topic": "general", "include_answer": boolParam(params, "include_answer"),
	}
	if depth, ok := params["search_depth"].(string); ok && depth != "" {
		payload["search_depth"] = depth
	}
	if timeRange, ok := params["time_range"].(string); ok && timeRange != "" {
		payload["time_range"] = timeRange
	}
	if topic, ok := params["topic"].(string); ok && topic != "" {
		payload["topic"] = topic
	}
	if domains := stringSliceParam(params, "include_domains"); len(domains) > 0 {
		payload["include_domains"] = domains
	}
	if domains := stringSliceParam(params, "exclude_domains"); len(domains) > 0 {
		payload["exclude_domains"] = domains
	}
	var document struct {
		Answer  string `json:"answer"`
		Results []struct {
			Title         string  `json:"title"`
			URL           string  `json:"url"`
			Content       string  `json:"content"`
			Score         float64 `json:"score"`
			PublishedDate string  `json:"published_date"`
		} `json:"results"`
	}
	cacheKey, cached, err := requestWeb("search", payload, 30*time.Second, &document)
	if err != nil || cached != nil {
		return cached, err
	}
	valid := document.Results[:0]
	for _, r := range document.Results {
		if strings.TrimSpace(r.URL) != "" && strings.TrimSpace(r.Content) != "" {
			valid = append(valid, r)
		}
	}
	document.Results = valid
	if len(document.Results) == 0 {
		return nil, ToolError{Code: ToolExecutionFailed, Message: "No usable web results", Suggestion: "尝试其他关键词或来源"}
	}
	var builder strings.Builder
	if document.Answer != "" {
		builder.WriteString("Answer: " + document.Answer + "\n\n")
	}
	for index, result := range document.Results {
		builder.WriteString(fmt.Sprintf("%d. %s\n%s\n", index+1, result.Title, result.URL))
		if result.PublishedDate != "" {
			builder.WriteString("Published: " + result.PublishedDate + "\n")
		}
		builder.WriteString(truncateString(result.Content, 500) + "\n\n")
	}
	output := strings.TrimSpace(builder.String())
	sharedWebClient.set(cacheKey, output)
	return output, nil
}

func (t *Toolkit) WebFetch(params map[string]any) (any, error) {
	urls := stringSliceParam(params, "urls")
	if len(urls) == 0 {
		if single, ok := params["url"].(string); ok && single != "" {
			urls = []string{single}
		}
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("urls is required")
	}
	if err := t.webAvailability(); err != nil {
		return nil, err
	}
	apiKey := t.Config.TavilyAPIKey
	payload := map[string]any{"api_key": apiKey, "urls": urls}
	if depth, ok := params["extract_depth"].(string); ok && depth != "" {
		payload["extract_depth"] = depth
	}
	if format, ok := params["format"].(string); ok && format != "" {
		payload["format"] = format
	}
	var document struct {
		Results []struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Content string `json:"raw_content"`
		} `json:"results"`
		FailedResults []struct {
			URL   string `json:"url"`
			Error string `json:"error"`
		} `json:"failed_results"`
	}
	cacheKey, cached, err := requestWeb("extract", payload, 60*time.Second, &document)
	if err != nil || cached != nil {
		return cached, err
	}
	var builder strings.Builder
	for index, result := range document.Results {
		if strings.TrimSpace(result.URL) == "" || strings.TrimSpace(result.Content) == "" {
			continue
		}
		builder.WriteString(fmt.Sprintf("## %d. %s\n%s\n\n", index+1, result.Title, result.URL))
		builder.WriteString(truncateString(result.Content, 8000) + "\n\n")
	}
	if builder.Len() == 0 {
		return nil, ToolError{Code: ToolExecutionFailed, Message: "No content fetched", Suggestion: "尝试其他来源"}
	}
	for _, failure := range document.FailedResults {
		builder.WriteString("Failed: " + failure.URL + " — " + failure.Error + "\n")
	}
	output := strings.TrimSpace(builder.String())
	sharedWebClient.set(cacheKey, output)
	return output, nil
}

func (t *Toolkit) ExpressReaction(params map[string]any) (any, error) {
	reactions := map[string]string{
		"like": "👍", "dislike": "👎", "excited": "🤩", "frustrated": "😔",
		"confused": "🤔", "speechless": "😑", "surprised": "😲", "sleepy": "🥱",
	}
	name, _ := params["reaction"].(string)
	name = strings.ToLower(strings.TrimSpace(name))
	emoji, ok := reactions[name]
	if !ok {
		return fmt.Sprintf("[express_reaction] 无效反应 '%s'，有效值: like, dislike, excited, frustrated, confused, speechless, surprised, sleepy", name), nil
	}
	comment := strings.TrimSpace(fmt.Sprint(params["comment"]))
	comment = strings.Join(strings.Fields(comment), " ")
	if len([]rune(comment)) > 50 {
		comment = string([]rune(comment)[:50])
	}
	suffix := ""
	if comment != "" {
		suffix = " " + comment
	}
	return "[express_reaction] 已表达 " + emoji + suffix, nil
}

func RegisterWebTools(registry *Registry, toolkit *Toolkit) error {
	definitions := []struct {
		meta ToolMeta
		fn   ToolFunc
	}{
		{
			meta: ToolMeta{
				Name: "web_search",
				Description: "搜索互联网并返回结构化结果。参数: query(搜索词,必填), max_results(默认5), " +
					"search_depth(basic|advanced), time_range(day|week|month|year), topic(general|news), " +
					"include_domains, exclude_domains。" +
					"[不适用] 搜索本地代码(用grep_search)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":           map[string]any{"type": "string", "description": "搜索查询词"},
						"max_results":     map[string]any{"type": "integer", "default": 5, "minimum": 1, "maximum": 20},
						"search_depth":    map[string]any{"type": "string", "enum": []any{"basic", "advanced"}},
						"time_range":      map[string]any{"type": "string", "enum": []any{"day", "week", "month", "year"}},
						"topic":           map[string]any{"type": "string", "enum": []any{"general", "news"}, "default": "general"},
						"include_answer":  map[string]any{"type": "boolean", "default": false},
						"include_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"exclude_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
					"required": []any{"query"},
				},
				RiskLevel: RiskLow, TimeoutSec: 30, RateLimitPerMin: 10,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.WebSearch,
		},
		{
			meta: ToolMeta{
				Name: "web_fetch",
				Description: "抓取已知 URL 的完整内容。参数: urls(URL 列表), extract_depth(basic|advanced), " +
					"format(markdown|text)。[不适用] 搜索网页(用web_search)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"urls":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"url":           map[string]any{"type": "string"},
						"extract_depth": map[string]any{"type": "string", "enum": []any{"basic", "advanced"}},
						"format":        map[string]any{"type": "string", "enum": []any{"markdown", "text"}},
					},
					"required": []any{"urls"},
				},
				RiskLevel: RiskLow, TimeoutSec: 60, RateLimitPerMin: 10,
				AuditEnabled: true, SourceType: "builtin", SourceID: "builtin",
				Enabled: true, ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.WebFetch,
		},
		{
			meta: ToolMeta{
				Name: "express_reaction",
				Description: "对用户问题表达一个表情反应（娱乐功能，完全可选，大多数问题不需要反应）。" +
					"[不适用] 需要完成具体任务或调用其他工具时。" +
					"参数: reaction(like|dislike|excited|frustrated|confused|speechless|surprised|sleepy), comment(可选短吐槽，最多50字)。",
				ParamSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reaction": map[string]any{"type": "string", "enum": []any{"like", "dislike", "excited", "frustrated", "confused", "speechless", "surprised", "sleepy"}},
						"comment":  map[string]any{"type": "string", "maxLength": 50},
					},
					"required": []any{"reaction"},
				},
				RiskLevel: RiskLow, TimeoutSec: 10, AuditEnabled: true,
				SourceType: "builtin", SourceID: "builtin", Enabled: true,
				ConcurrencySafe: true, ReadOnly: true,
			},
			fn: toolkit.ExpressReaction,
		},
	}
	for _, definition := range definitions {
		if definition.meta.Name == "web_search" || definition.meta.Name == "web_fetch" {
			definition.meta.Availability = toolkit.webAvailability
		}
		if err := registry.Register(definition.meta, definition.fn); err != nil {
			return err
		}
	}
	return nil
}

func boolParam(params map[string]any, key string) bool {
	value, _ := params[key].(bool)
	return value
}

func stringSliceParam(params map[string]any, key string) []string {
	value, ok := params[key]
	if !ok {
		return nil
	}
	switch items := value.(type) {
	case []string:
		return items
	case []any:
		out := []string{}
		for _, item := range items {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case string:
		if items == "" {
			return nil
		}
		return []string{items}
	default:
		return nil
	}
}

func truncateString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
