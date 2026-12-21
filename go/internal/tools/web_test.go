package tools

import (
	"agentnexus/internal/config"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWebAvailability(t *testing.T) {
	cfg := config.Default()
	kit := NewToolkit(&cfg, t.TempDir())
	reg := NewRegistry()
	if err := RegisterWebTools(reg, kit); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]map[string]any{"web_search": {"query": "agents"}, "web_fetch": {"urls": []any{"https://example.invalid"}}} {
		if strings.Contains(reg.AvailableDescription("agent"), name) || strings.Contains(fmt.Sprint(reg.ToOpenAITools("agent")), name) {
			t.Errorf("advertised %s without credentials", name)
		}
		_, err := reg.Invoke(name, args, "agent")
		var failure ToolError
		if !errors.As(err, &failure) || failure.Retryable || !strings.Contains(err.Error(), "tavily_api_key") {
			t.Errorf("%s unavailable: %v", name, err)
		}
	}
}

type webResponse func(*http.Request) (*http.Response, error)

func (f webResponse) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestWebProviderFailures(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	cfg := config.Default()
	cfg.TavilyAPIKey = t.Name()
	kit := NewToolkit(&cfg, t.TempDir())
	for _, test := range []struct {
		status int
		body   string
		retry  bool
	}{{429, "private body", true}, {401, "private body", false}, {503, "private body", true}, {200, "invalid", false}, {200, `{"results":[]}`, false}, {200, `{"results":[{}]}`, false}, {0, "", true}} {
		http.DefaultTransport = webResponse(func(req *http.Request) (*http.Response, error) {
			if test.status == 0 {
				return nil, fmt.Errorf("offline")
			}
			return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(test.body))}, nil
		})
		for _, call := range []ToolFunc{kit.WebSearch, kit.WebFetch} {
			_, err := call(map[string]any{"query": "example", "urls": []any{"https://example.invalid"}})
			var failure ToolError
			if !errors.As(err, &failure) || failure.Retryable != test.retry || strings.Contains(err.Error(), "private body") {
				t.Errorf("status %d got %v", test.status, err)
			}
		}
	}
}
