package regression

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"agentnexus/internal/agent"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
)

func TestProviderOpenAIStreamingAndUsage(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(
			contentChunk("Hello"), contentChunk(", "), contentChunk("world"), contentChunk("!"),
			finishChunk("stop"), usageChunk(50, 20),
		)
	})
	cfg := newTestConfig(t, mock.baseURL(), map[string]any{"llm_model_id": "openai/gpt-4o"})
	client := agent.NewLLMClient(cfg)
	client.MaxRetries = 1

	completion := client.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "hi"}}, nil, nil, nil, "none", nil)
	if completion.Error != "" {
		t.Fatalf("completion error: %s", completion.Error)
	}
	if completion.Text != "Hello, world!" {
		t.Fatalf("text = %q", completion.Text)
	}
	if client.LastUsage.InputTokens != 50 || client.LastUsage.OutputTokens != 20 {
		t.Fatalf("usage = %+v", client.LastUsage)
	}
	request := mock.request(t, 0)
	if request.Path != "/v1/chat/completions" {
		t.Fatalf("path = %q", request.Path)
	}
	if got := request.Header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("authorization = %q", got)
	}
	if got, _ := request.Body["model"].(string); got != "openai/gpt-4o" {
		t.Fatalf("model = %q", got)
	}
	if !strings.Contains(request.Raw, `"content":"hi"`) {
		t.Fatalf("message missing from request: %s", request.Raw)
	}
}

func TestProviderOpenAIToolCalls(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(
			toolCallChunk("call_abc", "search", `{"query":"test"}`),
			finishChunk("tool_calls"),
		)
	})
	cfg := newTestConfig(t, mock.baseURL(), map[string]any{
		"llm_model_id": "openai/gpt-4", "model_tool_calling": true,
	})
	client := agent.NewLLMClient(cfg)
	client.MaxRetries = 1
	tools := []map[string]any{{
		"type": "function",
		"function": map[string]any{
			"name": "search", "description": "search", "parameters": map[string]any{"type": "object"},
		},
	}}

	completion := client.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "search for test"}}, tools, nil, nil, "none", nil)
	if completion.Error != "" {
		t.Fatalf("completion error: %s", completion.Error)
	}
	calls := client.LastToolCalls
	if len(calls) != 1 || calls[0].Name != "search" {
		t.Fatalf("tool calls = %+v", calls)
	}
	if calls[0].Arguments["query"] != "test" {
		t.Fatalf("arguments = %+v", calls[0].Arguments)
	}
	request := mock.request(t, 0)
	toolsRaw, _ := request.Body["tools"].([]any)
	if len(toolsRaw) != 1 {
		t.Fatalf("tools not sent: %s", request.Raw)
	}
	if choice, _ := request.Body["tool_choice"].(string); choice != "auto" {
		t.Fatalf("tool_choice = %q", choice)
	}
}

func TestProviderReasoningContentPreserved(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(
			reasoningChunk("Let me think..."),
			contentChunk("The answer is 42"),
			finishChunk("stop"),
		)
	})
	cfg := newTestConfig(t, mock.baseURL(), map[string]any{"llm_model_id": "deepseek/deepseek-v4-flash"})
	client := agent.NewLLMClient(cfg)
	client.MaxRetries = 1

	completion := client.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "what is life?"}}, nil, nil, nil, "none", nil)
	if completion.Text != "The answer is 42" {
		t.Fatalf("text = %q", completion.Text)
	}
	if completion.Reasoning != "Let me think..." || client.LastReasoning != "Let me think..." {
		t.Fatalf("reasoning = %q / %q", completion.Reasoning, client.LastReasoning)
	}

	mock2 := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, answerSSE("Simple answer")
	})
	cfg2 := newTestConfig(t, mock2.baseURL(), map[string]any{"llm_model_id": "openai/gpt-4"})
	client2 := agent.NewLLMClient(cfg2)
	client2.MaxRetries = 1
	completion2 := client2.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "hi"}}, nil, nil, nil, "none", nil)
	if completion2.Text != "Simple answer" || client2.LastReasoning != "" {
		t.Fatalf("unexpected reasoning for plain answer: %q / %q", completion2.Text, client2.LastReasoning)
	}
}

func TestProviderTruncatedFinishReason(t *testing.T) {
	mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
		return http.StatusOK, sseEvents(contentChunk("partial..."), finishChunk("length"))
	})
	cfg := newTestConfig(t, mock.baseURL(), map[string]any{"llm_model_id": "openai/gpt-4"})
	client := agent.NewLLMClient(cfg)
	client.MaxRetries = 1

	completion := client.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "hi"}}, nil, nil, nil, "none", nil)
	if completion.Text != "partial..." || !client.LastTruncated {
		t.Fatalf("text=%q truncated=%v", completion.Text, client.LastTruncated)
	}
}

func TestProviderHTTPErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		model  string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"invalid api key"}}`, "openai/auth-model"},
		{"server_error", http.StatusInternalServerError, `{"error":"boom"}`, "openai/server-model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newMockLLM(t, func(int, capturedRequest) (int, string) {
				return tc.status, tc.body
			})
			cfg := newTestConfig(t, mock.baseURL(), map[string]any{"llm_model_id": tc.model})
			client := agent.NewLLMClient(cfg)
			client.MaxRetries = 1
			completion := client.Think(context.Background(),
				[]domain.Message{{Role: "user", Content: "hi"}}, nil, nil, nil, "none", nil)
			if completion.Error == "" || completion.Text != "" {
				t.Fatalf("expected empty answer with error, got %+v", completion)
			}
			if !strings.Contains(completion.Error, http.StatusText(tc.status)) && !strings.Contains(completion.Error, strconv.Itoa(tc.status)) {
				t.Fatalf("error does not include status %d: %s", tc.status, completion.Error)
			}
			if client.LastError == "" {
				t.Fatalf("LastError not recorded")
			}
		})
	}
}

func TestProviderConnectionErrorMapping(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	baseURL := closed.URL + "/v1"
	closed.Close()

	cfg := newTestConfig(t, baseURL, map[string]any{"llm_model_id": "offline/model"})
	client := agent.NewLLMClient(cfg)
	client.MaxRetries = 1
	completion := client.Think(context.Background(),
		[]domain.Message{{Role: "user", Content: "hi"}}, nil, nil, nil, "none", nil)
	if completion.Error == "" || completion.Text != "" {
		t.Fatalf("expected connection error, got %+v", completion)
	}
}

func TestProviderAnthropicWire(t *testing.T) {
	mock := newMockLLM(t, func(index int, _ capturedRequest) (int, string) {
		if index == 0 {
			return http.StatusOK, anthropicTextSSE("Claude answer")
		}
		return http.StatusOK, anthropicToolSSE("I'll search", "toolu_1", "search", `{"query":"test"}`)
	})
	provider := llm.AnthropicProvider{}
	result, err := provider.StreamChat(context.Background(), llm.Request{
		Model: "claude-4.5", APIKey: "sk-test", BaseURL: mock.server.URL,
		Messages:       []domain.Message{{Role: "user", Content: "hi"}},
		TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if result.Text != "Claude answer" || result.Usage.InputTokens != 10 || result.Usage.OutputTokens != 5 {
		t.Fatalf("result = %+v", result)
	}
	request := mock.request(t, 0)
	if request.Path != "/v1/messages" {
		t.Fatalf("path = %q", request.Path)
	}
	if got := request.Header.Get("x-api-key"); got != "sk-test" {
		t.Fatalf("x-api-key = %q", got)
	}
	if got := request.Header.Get("anthropic-version"); got != "2023-06-01" {
		t.Fatalf("anthropic-version = %q", got)
	}

	toolResult, err := provider.StreamChat(context.Background(), llm.Request{
		Model: "claude-4.5", APIKey: "sk-test", BaseURL: mock.server.URL,
		Messages:       []domain.Message{{Role: "user", Content: "search"}},
		TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("tool stream: %v", err)
	}
	if len(toolResult.ToolCalls) != 1 || toolResult.ToolCalls[0].Name != "search" {
		t.Fatalf("tool calls = %+v", toolResult.ToolCalls)
	}
	if toolResult.ToolCalls[0].Arguments["query"] != "test" {
		t.Fatalf("tool arguments = %+v", toolResult.ToolCalls[0].Arguments)
	}
	if toolResult.FinishReason != "tool_calls" {
		t.Fatalf("finish reason = %q", toolResult.FinishReason)
	}
}

func TestProviderSelectionByBaseURL(t *testing.T) {
	cases := []struct {
		base          string
		wantAnthropic bool
	}{
		{"https://api.anthropic.com", true},
		{"https://api.anthropic.com/v1", true},
		{"https://api.openai.com/v1", false},
		{"https://myresource.openai.azure.com", false},
		{"https://my-proxy.example.com/v1", false},
	}
	for _, tc := range cases {
		provider := llm.SelectProvider(tc.base)
		_, isAnthropic := provider.(llm.AnthropicProvider)
		if isAnthropic != tc.wantAnthropic {
			t.Fatalf("base %q: anthropic=%v want %v", tc.base, isAnthropic, tc.wantAnthropic)
		}
	}
	if _, err := (llm.AnthropicProvider{}).StreamChat(context.Background(), llm.Request{
		BaseURL: "https://api.anthropic.com",
	}); err != llm.ErrNoAPIKey {
		t.Fatalf("expected ErrNoAPIKey, got %v", err)
	}
}
