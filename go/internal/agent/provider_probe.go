package agent

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
)

type providerProbeTransport struct {
	status int
}

func (t *providerProbeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(request)
	if response != nil {
		t.status = response.StatusCode
	}
	return response, err
}

func ProbeProvider(ctx context.Context, baseURL, modelID, apiKey string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	transport := &providerProbeTransport{}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var provider llm.Provider = llm.OpenAIProvider{Client: client}
	if llm.IsAnthropicWire(baseURL) {
		provider = llm.AnthropicProvider{Client: client}
	}
	maxTokens := 128
	result, err := provider.StreamChat(ctx, llm.Request{
		Model: modelID, BaseURL: baseURL, APIKey: apiKey, MaxTokens: &maxTokens,
		Messages: []domain.Message{{Role: "user", Content: "Reply with the word ready."}},
	})
	if transport.status == 0 && errors.Is(err, llm.ErrNoAPIKey) {
		return http.StatusUnauthorized, err
	}
	if ctx.Err() != nil {
		return transport.status, ctx.Err()
	}
	if err != nil {
		return transport.status, err
	}
	if transport.status < 200 || transport.status >= 300 || strings.TrimSpace(result.Text) == "" {
		return transport.status, errors.New("no valid model reply")
	}
	return transport.status, nil
}
