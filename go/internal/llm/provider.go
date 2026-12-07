package llm

import (
	"context"
	"errors"
	"strings"

	"agentnexus/internal/domain"
)

var ErrNoAPIKey = errors.New("api key required")

type StreamResult struct {
	Text             string
	ToolCalls        []domain.ToolCall
	ReasoningContent string
	Usage            domain.Usage
	FinishReason     string
}

func (r StreamResult) Truncated() bool {
	return r.FinishReason == "length" || r.FinishReason == "max_tokens"
}

type TokenFunc func(text string, isReasoning bool)

type Request struct {
	Model             string
	APIKey            string
	BaseURL           string
	Messages          []domain.Message
	Temperature       float64
	Tools             []map[string]any
	ResponseFormat    map[string]any
	MaxTokens         *int
	TimeoutSeconds    int
	ParallelToolCalls *bool
	StreamOptions     map[string]any
	ReasoningEffort   *string
	OnToken           TokenFunc
}

func IsAnthropicWire(baseURL string) bool {
	return strings.Contains(strings.ToLower(baseURL), "anthropic.com")
}

func SelectProvider(baseURL string) Provider {
	if IsAnthropicWire(baseURL) {
		return AnthropicProvider{}
	}
	return OpenAIProvider{}
}

type Provider interface {
	StreamChat(ctx context.Context, req Request) (StreamResult, error)
}

func emit(onToken TokenFunc, text string, reasoning bool) {
	if onToken == nil || text == "" {
		return
	}
	onToken(text, reasoning)
}
