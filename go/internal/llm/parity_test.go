package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"agentnexus/internal/domain"
)

type llmFixture struct {
	Messages  []domain.Message `json:"messages"`
	Tools     []map[string]any `json:"tools"`
	OpenAI    providerFixture  `json:"openai"`
	Anthropic providerFixture  `json:"anthropic"`
}

type providerFixture struct {
	SSE      string         `json:"sse"`
	Request  map[string]any `json:"request"`
	Response map[string]any `json:"response"`
}

func loadLLMFixture(t *testing.T) llmFixture {
	t.Helper()
	raw, err := os.ReadFile("../../../parity/fixtures/llm.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture llmFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return fixture
}

func serveSSE(t *testing.T, body string, captured *map[string]any, headers *map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		*captured = map[string]any{"path": r.URL.Path, "body": decoded}
		*headers = map[string]string{
			"authorization":     r.Header.Get("Authorization"),
			"x-api-key":         r.Header.Get("x-api-key"),
			"anthropic-version": r.Header.Get("anthropic-version"),
		}
		w.Header().Set("content-type", "text/event-stream")
		_, _ = w.Write([]byte(body))
	}))
}

func resultMap(result StreamResult) map[string]any {
	usage := map[string]any{
		"input_tokens":  result.Usage.InputTokens,
		"output_tokens": result.Usage.OutputTokens,
	}
	if result.Usage.TotalTokens != 0 {
		usage["total_tokens"] = result.Usage.TotalTokens
	}
	if result.Usage.CacheHitTokens != 0 {
		usage["cache_hit_tokens"] = result.Usage.CacheHitTokens
	}
	if result.Usage.CacheMissTokens != 0 {
		usage["cache_miss_tokens"] = result.Usage.CacheMissTokens
	}
	calls := make([]any, 0, len(result.ToolCalls))
	for _, call := range result.ToolCalls {
		calls = append(calls, map[string]any{
			"id": call.ID, "name": call.Name, "arguments": call.Arguments,
		})
	}
	return map[string]any{
		"text":              result.Text,
		"tool_calls":        calls,
		"reasoning_content": result.ReasoningContent,
		"usage":             usage,
		"finish_reason":     result.FinishReason,
	}
}

func normalize(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

func diffValues(t *testing.T, path string, got, want any) {
	t.Helper()
	gotValue := reflect.ValueOf(got)
	wantValue := reflect.ValueOf(want)
	if gotValue.Kind() != wantValue.Kind() {
		t.Logf("%s: kind %s vs %s", path, gotValue.Kind(), wantValue.Kind())
		return
	}
	switch gotValue.Kind() {
	case reflect.Map:
		gotKeys := gotValue.MapKeys()
		for _, key := range gotKeys {
			wantItem := wantValue.MapIndex(key)
			if !wantItem.IsValid() {
				t.Logf("%s/%v: extra %v", path, key.Interface(), gotValue.MapIndex(key).Interface())
				continue
			}
			diffValues(t, path+"/"+key.String(), gotValue.MapIndex(key).Interface(), wantItem.Interface())
		}
		for _, key := range wantValue.MapKeys() {
			if !gotValue.MapIndex(key).IsValid() {
				t.Logf("%s/%v: missing %v", path, key.Interface(), wantValue.MapIndex(key).Interface())
			}
		}
	case reflect.Slice:
		if gotValue.Len() != wantValue.Len() {
			t.Logf("%s: len %d vs %d", path, gotValue.Len(), wantValue.Len())
		}
		limit := gotValue.Len()
		if wantValue.Len() < limit {
			limit = wantValue.Len()
		}
		for i := 0; i < limit; i++ {
			diffValues(t, fmt.Sprintf("%s[%d]", path, i), gotValue.Index(i).Interface(), wantValue.Index(i).Interface())
		}
	default:
		if !reflect.DeepEqual(got, want) {
			t.Logf("%s: got %v want %v", path, got, want)
		}
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func TestOpenAIProviderParity(t *testing.T) {
	fixture := loadLLMFixture(t)
	var captured map[string]any
	var headers map[string]string
	server := serveSSE(t, fixture.OpenAI.SSE, &captured, &headers)
	defer server.Close()

	maxTokens := 1234
	effort := "medium"
	parallel := true
	result, err := OpenAIProvider{}.StreamChat(context.Background(), Request{
		Model:             "model-x",
		APIKey:            "secret",
		BaseURL:           server.URL + "/v1",
		Messages:          fixture.Messages,
		Temperature:       0.2,
		Tools:             fixture.Tools,
		MaxTokens:         &maxTokens,
		ParallelToolCalls: &parallel,
		StreamOptions:     map[string]any{"include_usage": true},
		ReasoningEffort:   &effort,
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	wantRequest := normalize(fixture.OpenAI.Request).(map[string]any)
	captured["authorization"] = nullable(headers["authorization"])
	captured["x_api_key"] = nullable(headers["x-api-key"])
	captured["anthropic_version"] = nullable(headers["anthropic-version"])
	if !reflect.DeepEqual(normalize(captured), wantRequest) {
		diffValues(t, "", captured, wantRequest)
		t.Fatalf("request mismatch")
	}
	if headers["authorization"] != "Bearer secret" {
		t.Fatalf("authorization header %q", headers["authorization"])
	}
	got := normalize(resultMap(result))
	want := normalize(fixture.OpenAI.Response)
	if !reflect.DeepEqual(got, want) {
		diffValues(t, "", got, want)
		t.Fatalf("response mismatch")
	}
}

func TestAnthropicProviderParity(t *testing.T) {
	fixture := loadLLMFixture(t)
	var captured map[string]any
	var headers map[string]string
	server := serveSSE(t, fixture.Anthropic.SSE, &captured, &headers)
	defer server.Close()

	maxTokens := 1234
	effort := "medium"
	result, err := AnthropicProvider{}.StreamChat(context.Background(), Request{
		Model:           "claude-x",
		APIKey:          "secret",
		BaseURL:         server.URL,
		Messages:        fixture.Messages,
		Temperature:     0.2,
		Tools:           fixture.Tools,
		MaxTokens:       &maxTokens,
		ReasoningEffort: &effort,
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	wantRequest := normalize(fixture.Anthropic.Request).(map[string]any)
	captured["authorization"] = nullable(headers["authorization"])
	captured["x_api_key"] = nullable(headers["x-api-key"])
	captured["anthropic_version"] = nullable(headers["anthropic-version"])
	if !reflect.DeepEqual(normalize(captured), wantRequest) {
		diffValues(t, "", captured, wantRequest)
		t.Fatalf("request mismatch")
	}
	if headers["x-api-key"] != "secret" || headers["anthropic-version"] != "2023-06-01" {
		t.Fatalf("headers %v", headers)
	}
	got := normalize(resultMap(result))
	want := normalize(fixture.Anthropic.Response)
	if !reflect.DeepEqual(got, want) {
		diffValues(t, "", got, want)
		t.Fatalf("response mismatch")
	}
}
