package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"agentnexus/internal/llm"
)

type streamProviderFunc func(context.Context, llm.Request) (llm.StreamResult, error)

func (stream streamProviderFunc) StreamChat(ctx context.Context, request llm.Request) (llm.StreamResult, error) {
	return stream(ctx, request)
}

func TestCallerCancellationDoesNotCoolDownProvider(t *testing.T) {
	var cancelRequest context.CancelFunc
	client := &LLMClient{Model: t.Name(), Provider: streamProviderFunc(func(ctx context.Context, _ llm.Request) (llm.StreamResult, error) {
		if cancelRequest != nil {
			cancelRequest()
			return llm.StreamResult{}, ctx.Err()
		}
		return llm.StreamResult{Text: "ready"}, nil
	})}
	t.Cleanup(func() { clearFailure(client.ProviderName() + "/" + client.Model) })

	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		cancelRequest = cancel
		result := client.Think(ctx, nil, nil, nil, nil, "none", nil)
		cancel()
		if result.Error != context.Canceled.Error() {
			t.Fatalf("cancelled request returned %q", result.Error)
		}
	}
	cancelRequest = nil
	if text, err := client.Complete("next request"); err != nil || text != "ready" {
		t.Fatalf("provider unavailable after caller cancellations: %q, %v", text, err)
	}
}

func TestProviderFailuresStillTriggerCooldown(t *testing.T) {
	calls := 0
	client := &LLMClient{Model: t.Name(), Provider: streamProviderFunc(func(context.Context, llm.Request) (llm.StreamResult, error) {
		calls++
		return llm.StreamResult{}, errors.New("provider outage")
	})}
	t.Cleanup(func() { clearFailure(client.ProviderName() + "/" + client.Model) })

	for range 3 {
		if _, err := client.Complete("request"); err == nil || err.Error() != "provider outage" {
			t.Fatalf("expected provider failure, got %v", err)
		}
	}
	if _, err := client.Complete("next request"); err == nil || !strings.Contains(err.Error(), "in cooldown") || calls != 3 {
		t.Fatalf("expected cooldown after three provider calls, got %v after %d calls", err, calls)
	}
}
