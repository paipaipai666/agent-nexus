package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agentnexus/internal/domain"
)

type openAIToolDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAIChunk struct {
	Choices []struct {
		Delta struct {
			Content          *string           `json:"content"`
			ReasoningContent *string           `json:"reasoning_content"`
			ToolCalls        []openAIToolDelta `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens          int  `json:"prompt_tokens"`
		CompletionTokens      int  `json:"completion_tokens"`
		TotalTokens           int  `json:"total_tokens"`
		PromptCacheHitTokens  *int `json:"prompt_cache_hit_tokens"`
		PromptCacheMissTokens *int `json:"prompt_cache_miss_tokens"`
		PromptTokensDetails   *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

type openAIRequest struct {
	Model             string           `json:"model"`
	Messages          []domain.Message `json:"messages"`
	Temperature       float64          `json:"temperature"`
	Stream            bool             `json:"stream"`
	MaxTokens         *int             `json:"max_tokens,omitempty"`
	Tools             []map[string]any `json:"tools,omitempty"`
	ToolChoice        string           `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool            `json:"parallel_tool_calls,omitempty"`
	ResponseFormat    map[string]any   `json:"response_format,omitempty"`
	StreamOptions     map[string]any   `json:"stream_options,omitempty"`
	ReasoningEffort   *string          `json:"reasoning_effort,omitempty"`
	Thinking          map[string]any   `json:"thinking,omitempty"`
}

type OpenAIProvider struct {
	Client *http.Client
}

func (p OpenAIProvider) StreamChat(ctx context.Context, req Request) (StreamResult, error) {
	body, err := buildOpenAIBody(req)
	if err != nil {
		return StreamResult{}, err
	}
	result, retryable, err := p.post(ctx, req, body)
	if err == nil {
		return result, nil
	}
	if retryable {
		body.ReasoningEffort = nil
		body.Thinking = nil
		retried, _, retryErr := p.post(ctx, req, body)
		return retried, retryErr
	}
	return StreamResult{}, err
}

func buildOpenAIBody(req Request) (*openAIRequest, error) {
	body := &openAIRequest{
		Model:           req.Model,
		Messages:        req.Messages,
		Temperature:     req.Temperature,
		Stream:          true,
		MaxTokens:       req.MaxTokens,
		Tools:           req.Tools,
		ResponseFormat:  req.ResponseFormat,
		StreamOptions:   req.StreamOptions,
		ReasoningEffort: req.ReasoningEffort,
	}
	if len(req.Tools) > 0 {
		body.ToolChoice = "auto"
		body.ParallelToolCalls = req.ParallelToolCalls
	}
	if req.ReasoningEffort != nil {
		if *req.ReasoningEffort == "none" {
			body.Thinking = map[string]any{"type": "disabled"}
		} else {
			body.Thinking = map[string]any{"type": "enabled"}
		}
	}
	return body, nil
}

func (p OpenAIProvider) post(ctx context.Context, req Request, body *openAIRequest) (StreamResult, bool, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return StreamResult{}, false, err
	}
	url := strings.TrimRight(req.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return StreamResult{}, false, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.APIKey)
	}
	client := p.Client
	if client == nil {
		timeout := time.Duration(req.TimeoutSeconds) * time.Second
		if timeout <= 0 {
			timeout = 60 * time.Second
		}
		client = &http.Client{Timeout: timeout * 10}
	}
	response, err := client.Do(httpReq)
	if err != nil {
		return StreamResult{}, false, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		message := strings.ToLower(string(raw))
		retryable := strings.Contains(message, "reasoning_effort") || strings.Contains(message, "thinking")
		return StreamResult{}, retryable, fmt.Errorf("openai HTTP %d: %s", response.StatusCode, truncate(string(raw), 400))
	}
	return parseOpenAIStream(response.Body, req.OnToken)
}

func parseOpenAIStream(reader io.Reader, onToken TokenFunc) (StreamResult, bool, error) {
	result := StreamResult{}
	type buffer struct {
		id        string
		name      strings.Builder
		arguments strings.Builder
	}
	buffers := map[int]*buffer{}
	order := []int{}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk openAIChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			result.Usage = domain.Usage{
				InputTokens:     chunk.Usage.PromptTokens,
				OutputTokens:    chunk.Usage.CompletionTokens,
				TotalTokens:     chunk.Usage.TotalTokens,
				CacheHitTokens:  valueOrZero(chunk.Usage.PromptCacheHitTokens),
				CacheMissTokens: valueOrZero(chunk.Usage.PromptCacheMissTokens),
			}
			if chunk.Usage.PromptCacheHitTokens == nil && chunk.Usage.PromptTokensDetails != nil {
				result.Usage.CacheHitTokens = chunk.Usage.PromptTokensDetails.CachedTokens
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != nil {
			content := strings.ReplaceAll(strings.ReplaceAll(*delta.Content, "</think>", ""), "<think>", "")
			result.Text += content
			emit(onToken, content, false)
		}
		if delta.ReasoningContent != nil && *delta.ReasoningContent != "" {
			result.ReasoningContent += *delta.ReasoningContent
			emit(onToken, *delta.ReasoningContent, true)
		}
		for _, call := range delta.ToolCalls {
			buf, exists := buffers[call.Index]
			if !exists {
				buf = &buffer{}
				buffers[call.Index] = buf
				order = append(order, call.Index)
			}
			if call.ID != "" {
				buf.id = call.ID
			}
			buf.name.WriteString(call.Function.Name)
			buf.arguments.WriteString(call.Function.Arguments)
		}
		if chunk.Choices[0].FinishReason != nil && *chunk.Choices[0].FinishReason != "" {
			result.FinishReason = *chunk.Choices[0].FinishReason
		}
	}
	if err := scanner.Err(); err != nil {
		return StreamResult{}, false, err
	}
	for _, index := range order {
		buf := buffers[index]
		if buf.name.Len() == 0 {
			continue
		}
		result.ToolCalls = append(result.ToolCalls, domain.ToolCall{
			ID:        buf.id,
			Name:      buf.name.String(),
			Arguments: domain.ParseArguments(buf.arguments.String()),
		})
	}
	return result, false, nil
}

func valueOrZero(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
