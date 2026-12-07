package regression

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"agentnexus/internal/app"
	"agentnexus/internal/config"
)

type capturedRequest struct {
	Path   string
	Header http.Header
	Body   map[string]any
	Raw    string
}

type mockLLM struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []capturedRequest
	respond  func(index int, request capturedRequest) (status int, body string)
}

func newMockLLM(t *testing.T, respond func(index int, request capturedRequest) (int, string)) *mockLLM {
	t.Helper()
	mock := &mockLLM{respond: respond}
	mock.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		request := capturedRequest{Path: r.URL.Path, Header: r.Header.Clone(), Body: map[string]any{}, Raw: string(raw)}
		_ = json.Unmarshal(raw, &request.Body)
		mock.mu.Lock()
		index := len(mock.requests)
		mock.requests = append(mock.requests, request)
		mock.mu.Unlock()

		status, body := 200, answerSSE("pong")
		if mock.respond != nil {
			status, body = mock.respond(index, request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(mock.server.Close)
	return mock
}

func (m *mockLLM) baseURL() string { return m.server.URL + "/v1" }

func (m *mockLLM) snapshot() []capturedRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]capturedRequest(nil), m.requests...)
}

func (m *mockLLM) request(t *testing.T, index int) capturedRequest {
	t.Helper()
	requests := m.snapshot()
	if index < 0 || index >= len(requests) {
		t.Fatalf("request %d out of range (%d captured)", index, len(requests))
	}
	return requests[index]
}

func findRequestContaining(t *testing.T, mock *mockLLM, needle string) capturedRequest {
	t.Helper()
	for _, request := range mock.snapshot() {
		if strings.Contains(request.Raw, needle) {
			return request
		}
	}
	t.Fatalf("no request contained %q; captured %d request(s)", needle, len(mock.snapshot()))
	return capturedRequest{}
}

func newTestConfig(t *testing.T, baseURL string, overrides map[string]any) *config.Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENTNEXUS_HOME", home)
	data := map[string]any{
		"llm_model_id":     "mock-model",
		"llm_base_url":     baseURL,
		"llm_api_key":      "sk-test",
		"llm_timeout":      30,
		"max_agent_steps":  4,
		"skill_auto_route": false,
		"hooks_enabled":    false,
		"embedding_model":  "",
		"reranker_model":   "",
	}
	for key, value := range overrides {
		data[key] = value
	}
	cfg, err := config.FromMap(data, home)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if err := cfg.Finalize(home); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	return cfg
}

func newRuntime(t *testing.T, mock *mockLLM, overrides map[string]any) (*app.Runtime, string) {
	t.Helper()
	cfg := newTestConfig(t, mock.baseURL(), overrides)
	runtime, err := app.NewRuntime(cfg)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(runtime.Close)
	return runtime, t.TempDir()
}

func mustSession(t *testing.T, runtime *app.Runtime, workspace string) *app.Session {
	t.Helper()
	session, err := runtime.CreateSession("", "", workspace)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	return session
}

func runTurn(session *app.Session, question string) app.TurnResult {
	return session.RunTurn(context.Background(), question, "", "", nil, nil)
}

func quote(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func sseEvents(events ...string) string {
	var builder strings.Builder
	for _, event := range events {
		builder.WriteString("data: ")
		builder.WriteString(event)
		builder.WriteString("\n\n")
	}
	builder.WriteString("data: [DONE]\n\n")
	return builder.String()
}

func contentChunk(text string) string {
	return `{"choices":[{"index":0,"delta":{"role":"assistant","content":` + quote(text) + `}}]}`
}

func reasoningChunk(text string) string {
	return `{"choices":[{"index":0,"delta":{"reasoning_content":` + quote(text) + `}}]}`
}

func finishChunk(reason string) string {
	return `{"choices":[{"index":0,"delta":{},"finish_reason":` + quote(reason) + `}]}`
}

func usageChunk(input, output int) string {
	return fmt.Sprintf(`{"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":%d,"total_tokens":%d}}`,
		input, output, input+output)
}

func toolCallChunk(id, name, arguments string) string {
	return `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":` + quote(id) +
		`,"type":"function","function":{"name":` + quote(name) + `,"arguments":` + quote(arguments) + `}}]},"finish_reason":"tool_calls"}]}`
}

func answerSSE(text string) string {
	return sseEvents(contentChunk(text), finishChunk("stop"))
}

func answerSSEWithUsage(text string, input, output int) string {
	return sseEvents(contentChunk(text), finishChunk("stop"), usageChunk(input, output))
}

func anthropicSSE(events ...string) string {
	var builder strings.Builder
	for _, event := range events {
		builder.WriteString("data: ")
		builder.WriteString(event)
		builder.WriteString("\n\n")
	}
	return builder.String()
}

func anthropicTextSSE(text string) string {
	return anthropicSSE(
		`{"type":"message_start","message":{"usage":{"input_tokens":10}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+quote(text)+`}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`,
	)
}

func anthropicToolSSE(text, id, name, arguments string) string {
	return anthropicSSE(
		`{"type":"message_start","message":{"usage":{"input_tokens":10}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+quote(text)+`}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":`+quote(id)+`,"name":`+quote(name)+`}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":`+quote(arguments)+`}}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`,
	)
}
