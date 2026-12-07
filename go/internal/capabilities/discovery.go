package capabilities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"agentnexus/internal/config"
	"agentnexus/internal/domain"
	"agentnexus/internal/llm"
)

const (
	FailureBackoffSeconds = 30
	ProbeBudgetSeconds    = 5.0
)

var features = map[string]bool{
	"tool_calling": true, "json_mode": true, "json_schema": true,
	"parallel_tool_calls": true, "thinking": true, "stream_options": true,
}

type Evidence struct {
	Values           map[string]bool
	TransientFailure bool
}

type Snapshot struct {
	Status     string
	Result     map[string]bool
	RetryAfter float64
}

var (
	mu      sync.Mutex
	records = map[string]Snapshot{}
	pending = map[string]chan struct{}{}
)

type Discovery struct {
	Path       string
	LegacyPath string
}

func NewDiscovery(model, baseURL, apiKey string, configuration map[string]any) *Discovery {
	normalized := normalizeBaseURL(baseURL)
	credential := sha256.Sum256([]byte(apiKey))
	identity, _ := json.Marshal([]any{strings.TrimSpace(model), normalized, hex.EncodeToString(credential[:])})
	digest := sha256.Sum256(identity)
	home, _ := config.HomeDir()
	directory := filepath.Join(home, "capability-cache")
	legacyConfig := map[string]any{}
	for key, value := range configuration {
		if key != "unknown_features" {
			legacyConfig[key] = value
		}
	}
	legacyIdentity, _ := json.Marshal([]any{model, strings.TrimRight(baseURL, "/"), apiKey, legacyConfig})
	legacyDigest := sha256.Sum256(legacyIdentity)
	return &Discovery{
		Path:       filepath.Join(directory, hex.EncodeToString(digest[:])+".json"),
		LegacyPath: filepath.Join(directory, hex.EncodeToString(legacyDigest[:])+".json"),
	}
}

func NewDiscoveryAt(home, model, baseURL, apiKey string, configuration map[string]any) *Discovery {
	discovery := NewDiscovery(model, baseURL, apiKey, configuration)
	directory := filepath.Join(home, "capability-cache")
	discovery.Path = filepath.Join(directory, filepath.Base(discovery.Path))
	discovery.LegacyPath = filepath.Join(directory, filepath.Base(discovery.LegacyPath))
	return discovery
}

func normalizeBaseURL(baseURL string) string {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil {
		return strings.ToLower(strings.TrimRight(baseURL, "/"))
	}
	scheme := strings.ToLower(parsed.Scheme)
	authority := strings.ToLower(parsed.Host)
	if (scheme == "https" && strings.HasSuffix(authority, ":443")) ||
		(scheme == "http" && strings.HasSuffix(authority, ":80")) {
		authority = authority[:strings.LastIndex(authority, ":")]
	}
	normalized := url.URL{Scheme: scheme, Host: authority, Path: parsed.Path, RawQuery: parsed.RawQuery}
	return normalized.String()
}

func (d *Discovery) Snapshot() Snapshot {
	mu.Lock()
	defer mu.Unlock()
	snapshot := d.currentLocked()
	if _, exists := pending[d.Path]; exists {
		return Snapshot{Status: "probing", Result: snapshot.Result, RetryAfter: snapshot.RetryAfter}
	}
	return snapshot
}

func (d *Discovery) currentLocked() Snapshot {
	snapshot := d.read()
	if snapshot == nil {
		snapshot = &Snapshot{}
		if current, exists := records[d.Path]; exists {
			snapshot = &current
		}
	}
	values := map[string]bool{}
	for key, value := range snapshot.Result {
		values[key] = value
	}
	retryAfter := snapshot.RetryAfter
	if retryAfter <= float64(time.Now().UnixNano())/1e9 {
		retryAfter = 0
	}
	status := "unknown"
	if retryAfter > 0 {
		status = "failed"
	} else if len(values) > 0 {
		status = "ready"
	}
	if len(values) == 0 {
		values = nil
	}
	return Snapshot{Status: status, Result: values, RetryAfter: retryAfter}
}

func (d *Discovery) read() *Snapshot {
	path := d.Path
	if _, err := os.Stat(path); err != nil {
		path = d.LegacyPath
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var document map[string]any
	if json.Unmarshal(raw, &document) != nil {
		return nil
	}
	version, versionOK := document["version"].(float64)
	if !versionOK || (version != 1 && version != 2) {
		return nil
	}
	rawResult, ok := document["result"].(map[string]any)
	if !ok {
		return nil
	}
	result := map[string]bool{}
	for key, value := range rawResult {
		if !features[key] {
			return nil
		}
		boolean, ok := value.(bool)
		if !ok {
			return nil
		}
		result[key] = boolean
	}
	if version == 1 {
		if len(result) != 3 {
			return nil
		}
		expiry, ok := document["expires_at"].(float64)
		if !ok || math.IsNaN(expiry) || math.IsInf(expiry, 0) {
			return nil
		}
		confirmed := map[string]bool{}
		for feature, supported := range result {
			if supported {
				confirmed[feature] = true
			}
		}
		snapshot := &Snapshot{Result: confirmed}
		if len(confirmed) == 0 {
			snapshot.Result = nil
		}
		d.write(*snapshot)
		return snapshot
	}
	retryAfter, ok := document["retry_after"].(float64)
	if !ok || math.IsNaN(retryAfter) || math.IsInf(retryAfter, 0) || retryAfter < 0 {
		return nil
	}
	if len(result) == 0 {
		result = nil
	}
	return &Snapshot{Result: result, RetryAfter: retryAfter}
}

func (d *Discovery) write(snapshot Snapshot) {
	directory := filepath.Dir(d.Path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return
	}
	result := snapshot.Result
	if result == nil {
		result = map[string]bool{}
	}
	raw, _ := json.Marshal(map[string]any{
		"version": 2, "retry_after": snapshot.RetryAfter, "result": result,
	})
	temporary, err := os.CreateTemp(directory, "*.tmp")
	if err != nil {
		return
	}
	name := temporary.Name()
	if _, err := temporary.Write(raw); err != nil {
		temporary.Close()
		os.Remove(name)
		return
	}
	temporary.Close()
	_ = os.Rename(name, d.Path)
}

func (d *Discovery) Record(feature string, supported bool) error {
	if !features[feature] {
		return fmt.Errorf("unknown capability feature: %s", feature)
	}
	mu.Lock()
	defer mu.Unlock()
	snapshot := d.currentLocked()
	values := map[string]bool{}
	for key, value := range snapshot.Result {
		values[key] = value
	}
	if existing, ok := values[feature]; ok && existing == supported {
		return nil
	}
	values[feature] = supported
	updated := Snapshot{Status: "ready", Result: values, RetryAfter: snapshot.RetryAfter}
	records[d.Path] = updated
	d.write(updated)
	return nil
}

func (d *Discovery) Ensure(ctx context.Context, loader func(context.Context) Evidence, force bool) Snapshot {
	mu.Lock()
	if wait, exists := pending[d.Path]; exists {
		mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		return d.Snapshot()
	}
	snapshot := d.currentLocked()
	if !force && (snapshot.Result != nil || snapshot.RetryAfter > 0) {
		mu.Unlock()
		return snapshot
	}
	wait := make(chan struct{})
	pending[d.Path] = wait
	mu.Unlock()
	d.run(ctx, loader, wait)
	return d.Snapshot()
}

func (d *Discovery) Start(ctx context.Context, loader func(context.Context) Evidence, force bool) Snapshot {
	mu.Lock()
	if _, exists := pending[d.Path]; exists {
		mu.Unlock()
		return d.Snapshot()
	}
	snapshot := d.currentLocked()
	if !force && (snapshot.Result != nil || snapshot.RetryAfter > 0) {
		mu.Unlock()
		return snapshot
	}
	wait := make(chan struct{})
	pending[d.Path] = wait
	mu.Unlock()
	go d.run(ctx, loader, wait)
	return d.Snapshot()
}

func (d *Discovery) run(ctx context.Context, loader func(context.Context) Evidence, wait chan struct{}) {
	evidence := Evidence{TransientFailure: true}
	if loader != nil {
		func() {
			defer func() { _ = recover() }()
			evidence = loader(ctx)
		}()
	}
	mu.Lock()
	current := d.currentLocked()
	values := map[string]bool{}
	for key, value := range current.Result {
		values[key] = value
	}
	for key, value := range evidence.Values {
		if features[key] {
			values[key] = value
		}
	}
	failed := evidence.TransientFailure || len(values) == 0
	retryAfter := 0.0
	if failed {
		retryAfter = float64(time.Now().Unix()) + FailureBackoffSeconds
	}
	snapshot := Snapshot{Result: values, RetryAfter: retryAfter}
	if len(values) == 0 {
		snapshot.Result = nil
	}
	d.write(snapshot)
	records[d.Path] = snapshot
	if len(records) > 512 {
		for key := range records {
			delete(records, key)
			break
		}
	}
	delete(pending, d.Path)
	close(wait)
	mu.Unlock()
}

var probeTool = map[string]any{
	"type": "function",
	"function": map[string]any{
		"name": "noop", "description": "Do nothing. Call this tool when the user asks you to.",
		"parameters": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	},
}

func Probe(ctx context.Context, provider llm.Provider, model, apiKey, baseURL string, timeout int, record func(string, bool)) Evidence {
	values := map[string]bool{}
	confirm := func(feature string, supported bool) {
		values[feature] = supported
		if record != nil {
			record(feature, supported)
		}
	}
	if provider == nil {
		return Evidence{TransientFailure: true}
	}
	deadline := time.Now().Add(time.Duration(math.Min(float64(timeout), ProbeBudgetSeconds)) * time.Second)
	probeCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	call := func(content string, tools []map[string]any, format map[string]any, maxTokens int) (llm.StreamResult, error) {
		tokens := maxTokens
		return provider.StreamChat(probeCtx, llm.Request{
			Model: model, APIKey: apiKey, BaseURL: baseURL,
			Messages:    []domain.Message{{Role: "user", Content: content}},
			Temperature: 0, Tools: tools, ResponseFormat: format, MaxTokens: &tokens,
		})
	}
	result, err := call("Call the noop tool.", []map[string]any{probeTool}, nil, 64)
	if err != nil {
		rejected := UnsupportedCapability(err)
		if rejected == "" {
			return Evidence{Values: values, TransientFailure: true}
		}
		confirm(rejected, false)
	} else if len(result.ToolCalls) > 0 {
		confirm("tool_calling", true)
	}
	if values["tool_calling"] {
		parallel, err := call("Call the noop tool twice — make both calls in this single response.", []map[string]any{probeTool}, nil, 128)
		if err != nil {
			rejected := UnsupportedCapability(err)
			if rejected == "parallel_tool_calls" {
				confirm(rejected, false)
				return Evidence{Values: values}
			}
			return Evidence{Values: values, TransientFailure: true}
		}
		if len(parallel.ToolCalls) >= 2 {
			confirm("parallel_tool_calls", true)
		}
		return Evidence{Values: values}
	}
	if supported, exists := values["tool_calling"]; exists && !supported {
		format := map[string]any{"type": "json_object"}
		jsonResult, err := call(`Reply with exactly: {"ok": true}`, nil, format, 64)
		if err != nil {
			rejected := UnsupportedCapability(err)
			if rejected == "json_mode" {
				confirm(rejected, false)
			} else {
				return Evidence{Values: values, TransientFailure: true}
			}
		} else {
			var decoded map[string]any
			if json.Unmarshal([]byte(jsonResult.Text), &decoded) != nil {
				return Evidence{Values: values}
			}
			confirm("json_mode", true)
		}
	}
	return Evidence{Values: values}
}

func UnsupportedCapability(err error) string {
	if err == nil {
		return ""
	}
	if _, ok := err.(interface{ Timeout() bool }); ok {
		return ""
	}
	message := strings.ToLower(err.Error())
	status := 0
	for _, token := range []string{"error code ", "status code ", "http ", "status "} {
		if index := strings.Index(message, token); index >= 0 {
			rest := message[index+len(token):]
			if len(rest) >= 3 {
				fmt.Sscanf(rest[:3], "%d", &status)
				break
			}
		}
	}
	if status != 0 && status != 400 && status != 422 {
		return ""
	}
	if status == 0 && (strings.Contains(message, "timeout") || strings.Contains(message, "connection") ||
		strings.Contains(message, "network") || strings.Contains(message, "rate limit")) {
		return ""
	}
	rejected := false
	for _, token := range []string{"not support", "unsupported", "doesn't support", "unknown parameter",
		"unrecognized parameter", "not allowed", "not available", "unsupported_parameter", "unknown_parameter"} {
		if strings.Contains(message, token) {
			rejected = true
			break
		}
	}
	if !rejected {
		return ""
	}
	switch {
	case strings.Contains(message, "parallel_tool_calls"):
		return "parallel_tool_calls"
	case strings.Contains(message, "stream_options"):
		return "stream_options"
	case strings.Contains(message, "reasoning_effort") || strings.Contains(message, "thinking"):
		return "thinking"
	case strings.Contains(message, "json_schema"):
		return "json_schema"
	case strings.Contains(message, "response_format") || strings.Contains(message, "json_object") || strings.Contains(message, "json mode"):
		return "json_mode"
	case strings.Contains(message, "tools") || strings.Contains(message, "tool_calling") || strings.Contains(message, "function_call"):
		return "tool_calling"
	}
	return ""
}

func FeatureNames() []string {
	out := make([]string, 0, len(features))
	for name := range features {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
