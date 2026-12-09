package agent

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/capabilities"
	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
	"agentnexus/internal/react"
)

const maxRetries = 3

type Completion struct {
	Text         string
	ToolCalls    []domain.ToolCall
	Reasoning    string
	Usage        domain.Usage
	FinishReason string
	Error        string
}

type LLMClient struct {
	Provider   llm.Provider
	Model      string
	APIKey     string
	BaseURL    string
	Timeout    int
	Caps       react.ModelCapabilities
	Tracker    *react.SessionCapabilityTracker
	MaxRetries int

	LastUsage        domain.Usage
	LastError        string
	LastToolCalls    []domain.ToolCall
	LastTruncated    bool
	LastReasoning    string
	LastFinishReason string

	mu sync.Mutex
}

type providerHealth struct {
	failures int
	last     time.Time
}

var healthMu sync.Mutex
var providerHealthMap = map[string]providerHealth{}

func NewLLMClient(cfg *config.Config) *LLMClient {
	model, baseURL, apiKey, timeout := cfg.ActiveProfile()
	return &LLMClient{
		Provider:   llm.SelectProvider(baseURL),
		Model:      model,
		APIKey:     apiKey,
		BaseURL:    baseURL,
		Timeout:    timeout,
		Caps:       ResolveCapabilities(cfg, model, baseURL, apiKey),
		Tracker:    react.NewSessionCapabilityTracker(),
		MaxRetries: maxRetries,
	}
}

func ResolveCapabilities(cfg *config.Config, model, baseURL, apiKey string) react.ModelCapabilities {
	caps := DetectCapabilities(cfg, model, baseURL)
	if snapshot := capabilities.NewDiscovery(model, baseURL, apiKey, nil).Snapshot(); snapshot.Result != nil {
		caps = applyEvidence(caps, snapshot.Result)
	}
	return caps
}

func DetectCapabilities(cfg *config.Config, model, baseURL string) react.ModelCapabilities {
	caps := react.DefaultCapabilities()
	caps.UnknownFeatures = map[string]struct{}{"tool_calling": {}, "json_mode": {}, "parallel_tool_calls": {}}
	if cfg.ModelToolCalling != nil {
		caps.SupportsToolCalling = *cfg.ModelToolCalling
		caps.FromDefaultFallback = false
		delete(caps.UnknownFeatures, "tool_calling")
	}
	if cfg.ModelJSONMode != nil {
		caps.SupportsJSONMode = *cfg.ModelJSONMode
		caps.FromDefaultFallback = false
		delete(caps.UnknownFeatures, "json_mode")
	}
	if cfg.ModelThinking != nil {
		caps.SupportsThinking = *cfg.ModelThinking
	}
	switch cfg.ModelThinkingEffort {
	case "none", "low", "medium", "high":
		caps.ThinkingEffort = cfg.ModelThinkingEffort
	default:
		caps.ThinkingEffort = "medium"
	}
	if entry := cfg.FindModelOverride(model, baseURL); entry != nil && entry.Override != nil {
		override := entry.Override
		if override.ContextLength != nil {
			caps.MaxContextTokens = *override.ContextLength
		}
		if override.MaxOutputTokens != nil {
			caps.MaxOutputTokens = *override.MaxOutputTokens
		}
		if override.SupportsVision != nil {
			caps.SupportsVision = *override.SupportsVision
		}
		if override.SupportsToolCalling != nil {
			caps.SupportsToolCalling = *override.SupportsToolCalling
			delete(caps.UnknownFeatures, "tool_calling")
		}
		if override.SupportsJSONMode != nil {
			caps.SupportsJSONMode = *override.SupportsJSONMode
			delete(caps.UnknownFeatures, "json_mode")
		}
		if override.SupportsJSONSchema != nil {
			caps.SupportsJSONSchema = *override.SupportsJSONSchema
		}
		if override.SupportsThinking != nil {
			caps.SupportsThinking = *override.SupportsThinking
		}
		if override.SupportsParallelToolCalls != nil {
			caps.SupportsParallelToolCalls = *override.SupportsParallelToolCalls
			caps.ParallelExplicit = true
			delete(caps.UnknownFeatures, "parallel_tool_calls")
		}
		if override.SupportsToolCalling != nil || override.SupportsJSONMode != nil {
			caps.FromDefaultFallback = false
		}
	}
	return caps
}

func applyEvidence(caps react.ModelCapabilities, values map[string]bool) react.ModelCapabilities {
	if supported, exists := values["tool_calling"]; exists {
		caps.SupportsToolCalling = supported
		delete(caps.UnknownFeatures, "tool_calling")
		caps.FromDefaultFallback = false
	}
	if supported, exists := values["json_mode"]; exists {
		caps.SupportsJSONMode = supported
		delete(caps.UnknownFeatures, "json_mode")
		caps.FromDefaultFallback = false
	}
	if supported, exists := values["json_schema"]; exists {
		caps.SupportsJSONSchema = supported
	}
	if supported, exists := values["thinking"]; exists {
		caps.SupportsThinking = supported
	}
	if supported, exists := values["parallel_tool_calls"]; exists {
		caps.SupportsParallelToolCalls = supported
		delete(caps.UnknownFeatures, "parallel_tool_calls")
	}
	return caps
}

func (c *LLMClient) IsConfigured() bool {
	return c.APIKey != "" && c.BaseURL != ""
}

func (c *LLMClient) Think(ctx context.Context, messages []domain.Message, tools []map[string]any, responseFormat map[string]any, thinking *bool, effort string, onToken llm.TokenFunc) Completion {
	c.mu.Lock()
	c.LastUsage = domain.Usage{}
	c.LastError = ""
	c.LastToolCalls = nil
	c.LastTruncated = false
	c.LastReasoning = ""
	c.LastFinishReason = ""
	c.mu.Unlock()

	providerTools := []map[string]any(nil)
	parallel := (*bool)(nil)
	if len(tools) > 0 && c.Tracker.IsAvailable("tool_calling", react.ProtocolAvailable(c.Caps, "tool_calling")) {
		providerTools = tools
		if c.Tracker.IsAvailable("parallel_tool_calls", c.Caps.SupportsParallelToolCalls) {
			value := true
			parallel = &value
		}
	}
	reasoningEffort := c.reasoningEffort(thinking, effort)
	providerFormat := map[string]any(nil)
	if responseFormat != nil {
		if c.Tracker.IsAvailable("json_mode", react.ProtocolAvailable(c.Caps, "json_mode")) {
			providerFormat = responseFormat
		}
	}
	streamOptions := map[string]any{"include_usage": true}
	maxTokens := c.Caps.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 32768
	}

	attempts := c.MaxRetries
	if attempts < 1 {
		attempts = 1
	}
	var result llm.StreamResult
	for attempt := 0; attempt < attempts; attempt++ {
		key := fmt.Sprintf("%s/%s", c.ProviderName(), c.Model)
		if coolingDown(key) {
			c.LastError = fmt.Sprintf("provider %s in cooldown after repeated failures", key)
			return Completion{Error: c.LastError}
		}
		response, err := c.Provider.StreamChat(ctx, llm.Request{
			Model:             c.Model,
			APIKey:            c.APIKey,
			BaseURL:           c.BaseURL,
			Messages:          messages,
			Temperature:       0,
			Tools:             providerTools,
			ResponseFormat:    providerFormat,
			MaxTokens:         &maxTokens,
			TimeoutSeconds:    c.Timeout,
			ParallelToolCalls: parallel,
			StreamOptions:     streamOptions,
			ReasoningEffort:   &reasoningEffort,
			OnToken:           onToken,
		})
		if err != nil {
			c.LastError = err.Error()
			recordFailure(key)
			if attempt < attempts-1 && isTransient(err) {
				delay := 2.0 * float64(int(1)<<attempt) * (0.5 + rand.Float64())
				select {
				case <-time.After(time.Duration(delay * float64(time.Second))):
				case <-ctx.Done():
					return Completion{Error: ctx.Err().Error()}
				}
				continue
			}
			return Completion{Error: c.LastError}
		}
		result = response
		if response.Text != "" || len(response.ToolCalls) > 0 {
			clearFailure(key)
			break
		}
		if attempt < attempts-1 {
			delay := 2.0 * float64(int(1)<<attempt) * (0.5 + rand.Float64())
			select {
			case <-time.After(time.Duration(delay * float64(time.Second))):
			case <-ctx.Done():
				return Completion{Error: ctx.Err().Error()}
			}
		}
	}
	c.LastUsage = result.Usage
	c.LastToolCalls = result.ToolCalls
	c.LastTruncated = result.Truncated()
	c.LastReasoning = result.ReasoningContent
	c.LastFinishReason = result.FinishReason
	c.LastError = ""
	return Completion{
		Text: result.Text, ToolCalls: result.ToolCalls, Reasoning: result.ReasoningContent,
		Usage: result.Usage, FinishReason: result.FinishReason,
	}
}

func (c *LLMClient) Complete(prompt string) (string, error) {
	thinking := false
	completion := c.Think(context.Background(), []domain.Message{{Role: "user", Content: prompt}}, nil, nil, &thinking, "none", nil)
	if completion.Error != "" {
		return "", fmt.Errorf("%s", completion.Error)
	}
	return completion.Text, nil
}

func (c *LLMClient) ProviderName() string {
	if llm.IsAnthropicWire(c.BaseURL) {
		return "AnthropicMessagesProvider"
	}
	return "OpenAIProvider"
}

func (c *LLMClient) reasoningEffort(thinking *bool, effort string) string {
	if effort == "none" {
		return "none"
	}
	shouldThink := c.Caps.SupportsThinking
	if thinking != nil {
		shouldThink = *thinking
	}
	canThink := shouldThink && c.Tracker.IsAvailable("thinking", c.Caps.SupportsThinking)
	switch effort {
	case "low", "medium", "high":
		if canThink {
			return effort
		}
		return "none"
	}
	if canThink {
		if c.Caps.ThinkingEffort != "none" {
			return c.Caps.ThinkingEffort
		}
		return "medium"
	}
	return "none"
}

func isTransient(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, token := range []string{"connection", "ssl", "timeout", "server", "unexpected_eof", "incomplete", "peer closed", "429", "503"} {
		if strings.Contains(message, token) {
			return true
		}
	}
	return false
}

func coolingDown(key string) bool {
	healthMu.Lock()
	defer healthMu.Unlock()
	health, ok := providerHealthMap[key]
	if !ok || health.failures < 3 {
		return false
	}
	if time.Since(health.last) < 60*time.Second {
		return true
	}
	delete(providerHealthMap, key)
	return false
}

func recordFailure(key string) {
	healthMu.Lock()
	defer healthMu.Unlock()
	health := providerHealthMap[key]
	health.failures++
	health.last = time.Now()
	providerHealthMap[key] = health
}

func clearFailure(key string) {
	healthMu.Lock()
	defer healthMu.Unlock()
	delete(providerHealthMap, key)
}

func stringOrEmpty(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
