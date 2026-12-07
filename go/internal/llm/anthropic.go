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

const anthropicVersion = "2023-06-01"
const anthropicDefaultBase = "https://api.anthropic.com"

type AnthropicProvider struct {
	Client *http.Client
}

func contentToText(content any) string {
	switch value := content.(type) {
	case nil:
		return ""
	case string:
		return value
	case []any:
		var out strings.Builder
		for _, item := range value {
			switch block := item.(type) {
			case map[string]any:
				if block["type"] == "text" {
					if text, ok := block["text"].(string); ok {
						out.WriteString(text)
					}
				}
			case string:
				out.WriteString(block)
			}
		}
		return out.String()
	default:
		return fmt.Sprint(value)
	}
}

func parseToolArguments(raw any) map[string]any {
	switch value := raw.(type) {
	case nil:
		return map[string]any{}
	case map[string]any:
		return value
	case string:
		if strings.TrimSpace(value) == "" {
			return map[string]any{}
		}
		var parsed any
		if err := json.Unmarshal([]byte(value), &parsed); err != nil {
			return map[string]any{"raw": value}
		}
		if object, ok := parsed.(map[string]any); ok {
			return object
		}
		return map[string]any{"value": parsed}
	default:
		return map[string]any{"value": value}
	}
}

func ToAnthropicPayload(messages []domain.Message, model string, temperature float64, tools []map[string]any, maxTokens *int, reasoningEffort *string) map[string]any {
	systemParts := []string{}
	outMessages := []any{}
	for _, message := range messages {
		switch message.Role {
		case "system":
			systemParts = append(systemParts, contentToText(message.Content))
		case "tool":
			outMessages = append(outMessages, map[string]any{
				"role": "user",
				"content": []any{map[string]any{
					"type":        "tool_result",
					"tool_use_id": message.ToolCallID,
					"content":     contentToText(message.Content),
				}},
			})
		case "assistant":
			blocks := []any{}
			text := contentToText(message.Content)
			if text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": text})
			}
			for _, call := range message.ToolCalls {
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Function.Name,
					"input": parseToolArguments(call.Function.Arguments),
				})
			}
			reasoning := message.ReasoningContent
			if reasoning != "" {
				blocks = append([]any{map[string]any{"type": "thinking", "thinking": reasoning, "signature": ""}}, blocks...)
			}
			var content any = blocks
			if len(blocks) == 0 {
				content = contentToText(message.Content)
			}
			outMessages = append(outMessages, map[string]any{"role": "assistant", "content": content})
		default:
			if blocks, ok := message.Content.([]any); ok {
				converted := []any{}
				for _, item := range blocks {
					block, ok := item.(map[string]any)
					if !ok {
						continue
					}
					switch block["type"] {
					case "text":
						text, _ := block["text"].(string)
						converted = append(converted, map[string]any{"type": "text", "text": text})
					case "image_url":
						image, _ := block["image_url"].(map[string]any)
						url, _ := image["url"].(string)
						if strings.HasPrefix(url, "data:") && strings.Contains(url, ";base64,") {
							mediaType, data, _ := strings.Cut(strings.TrimPrefix(url, "data:"), ";base64,")
							converted = append(converted, map[string]any{
								"type": "image",
								"source": map[string]any{
									"type":       "base64",
									"media_type": mediaType,
									"data":       data,
								},
							})
						}
					}
				}
				outMessages = append(outMessages, map[string]any{"role": "user", "content": converted})
				continue
			}
			outMessages = append(outMessages, map[string]any{"role": "user", "content": contentToText(message.Content)})
		}
	}

	body := map[string]any{
		"model":       model,
		"max_tokens":  8192,
		"messages":    outMessages,
		"temperature": temperature,
		"stream":      true,
	}
	if maxTokens != nil {
		body["max_tokens"] = *maxTokens
	}
	system := []string{}
	for _, part := range systemParts {
		if part != "" {
			system = append(system, part)
		}
	}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	if len(tools) > 0 {
		converted := []any{}
		for _, tool := range tools {
			function, _ := tool["function"].(map[string]any)
			if function == nil {
				continue
			}
			parameters := function["parameters"]
			if parameters == nil {
				parameters = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			converted = append(converted, map[string]any{
				"name":         stringOrEmpty(function["name"]),
				"description":  stringOrEmpty(function["description"]),
				"input_schema": parameters,
			})
		}
		if len(converted) > 0 {
			body["tools"] = converted
			body["tool_choice"] = map[string]any{"type": "auto"}
		}
	}
	if reasoningEffort != nil && *reasoningEffort != "none" {
		budget := 8192
		switch *reasoningEffort {
		case "low":
			budget = 1024
		case "medium":
			budget = 4096
		}
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	return body
}

func stringOrEmpty(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func (p AnthropicProvider) StreamChat(ctx context.Context, req Request) (StreamResult, error) {
	if req.APIKey == "" {
		return StreamResult{}, ErrNoAPIKey
	}
	root := strings.TrimRight(req.BaseURL, "/")
	if root == "" {
		root = anthropicDefaultBase
	}
	root = strings.TrimSuffix(root, "/v1")
	url := root + "/v1/messages"
	body := ToAnthropicPayload(req.Messages, req.Model, req.Temperature, req.Tools, req.MaxTokens, req.ReasoningEffort)
	payload, err := json.Marshal(body)
	if err != nil {
		return StreamResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return StreamResult{}, err
	}
	httpReq.Header.Set("x-api-key", req.APIKey)
	httpReq.Header.Set("anthropic-version", anthropicVersion)
	httpReq.Header.Set("content-type", "application/json")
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
		return StreamResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return StreamResult{}, fmt.Errorf("Anthropic HTTP %d: %s", response.StatusCode, truncate(string(raw), 400))
	}
	return parseAnthropicStream(response.Body, req.OnToken)
}

type anthropicToolBuffer struct {
	id        string
	name      string
	arguments strings.Builder
	index     int
}

func parseAnthropicStream(reader io.Reader, onToken TokenFunc) (StreamResult, error) {
	result := StreamResult{}
	toolBuffers := map[string]*anthropicToolBuffer{}
	toolOrder := []string{}
	stopReason := ""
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
		var event map[string]any
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		eventType, _ := event["type"].(string)
		switch eventType {
		case "message_start":
			message, _ := event["message"].(map[string]any)
			usage, _ := message["usage"].(map[string]any)
			result.Usage.InputTokens = intValue(usage["input_tokens"])
			result.Usage.CacheHitTokens = intValue(usage["cache_read_input_tokens"])
			result.Usage.CacheMissTokens = intValue(usage["cache_creation_input_tokens"])
		case "content_block_start":
			index := intValue(event["index"])
			block, _ := event["content_block"].(map[string]any)
			blockType, _ := block["type"].(string)
			if blockType == "tool_use" {
				id := stringOrEmpty(block["id"])
				if id == "" {
					id = fmt.Sprintf("toolu_%d", index)
				}
				buf := &anthropicToolBuffer{id: id, name: stringOrEmpty(block["name"]), index: index}
				toolBuffers[id] = buf
				toolOrder = append(toolOrder, id)
			}
			if blockType == "thinking" {
				if thinking := stringOrEmpty(block["thinking"]); thinking != "" {
					result.ReasoningContent += thinking
					emit(onToken, thinking, true)
				}
			}
			if blockType == "text" {
				if text := stringOrEmpty(block["text"]); text != "" {
					result.Text += text
					emit(onToken, text, false)
				}
			}
		case "content_block_delta":
			index := intValue(event["index"])
			delta, _ := event["delta"].(map[string]any)
			switch stringOrEmpty(delta["type"]) {
			case "text_delta":
				text := stringOrEmpty(delta["text"])
				result.Text += text
				emit(onToken, text, false)
			case "thinking_delta":
				thinking := stringOrEmpty(delta["thinking"])
				result.ReasoningContent += thinking
				emit(onToken, thinking, true)
			case "input_json_delta":
				partial := stringOrEmpty(delta["partial_json"])
				for _, id := range toolOrder {
					if toolBuffers[id].index == index {
						toolBuffers[id].arguments.WriteString(partial)
						break
					}
				}
			}
		case "message_delta":
			delta, _ := event["delta"].(map[string]any)
			if reason := stringOrEmpty(delta["stop_reason"]); reason != "" {
				stopReason = reason
			}
			usage, _ := event["usage"].(map[string]any)
			if value, exists := usage["output_tokens"]; exists {
				result.Usage.OutputTokens = intValue(value)
			}
		case "error":
			return StreamResult{}, fmt.Errorf("Anthropic stream error: %v", event["error"])
		}
	}
	if err := scanner.Err(); err != nil {
		return StreamResult{}, err
	}
	for _, id := range toolOrder {
		buf := toolBuffers[id]
		if buf.name == "" {
			continue
		}
		raw := buf.arguments.String()
		if strings.TrimSpace(raw) == "" {
			raw = "{}"
		}
		result.ToolCalls = append(result.ToolCalls, domain.ToolCall{
			ID:        buf.id,
			Name:      buf.name,
			Arguments: parseToolArguments(raw),
		})
	}
	mapped, ok := map[string]string{
		"end_turn": "stop", "max_tokens": "max_tokens", "tool_use": "tool_calls",
		"stop_sequence": "stop", "refusal": "content_filter",
	}[stopReason]
	if ok {
		result.FinishReason = mapped
	} else if stopReason != "" {
		result.FinishReason = stopReason
	} else if len(result.ToolCalls) > 0 {
		result.FinishReason = "tool_calls"
	} else {
		result.FinishReason = "stop"
	}
	if result.Usage.InputTokens != 0 || result.Usage.OutputTokens != 0 {
		result.Usage.TotalTokens = result.Usage.InputTokens + result.Usage.OutputTokens
	}
	return result, nil
}

func intValue(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		parsed, _ := v.Int64()
		return int(parsed)
	default:
		return 0
	}
}
