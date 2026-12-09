package tools

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

type ToolMeta struct {
	Name            string
	Description     string
	ParamSchema     map[string]any
	AllowedAgents   []string
	RiskLevel       RiskLevel
	RequireHITL     bool
	TimeoutSec      int
	RateLimitPerMin int
	OutputSchema    map[string]any
	AuditEnabled    bool
	SourceType      string
	SourceID        string
	Enabled         bool
	Recoverable     bool
	ConcurrencySafe bool
	Lane            string
	ReadOnly        bool
}

type AuditEntry struct {
	ToolName      string  `json:"tool_name"`
	Caller        string  `json:"caller"`
	Params        string  `json:"params"`
	ResultSummary string  `json:"result_summary"`
	DurationMS    float64 `json:"duration_ms"`
	HITLTriggered bool    `json:"hitl_triggered"`
	Error         *string `json:"error"`
	Timestamp     float64 `json:"timestamp"`
	RiskLevel     string  `json:"risk_level"`
	Status        string  `json:"status"`
	Gate          string  `json:"gate"`
	SchemaValid   string  `json:"schema_validation"`
	HITLDecision  string  `json:"hitl_decision"`
}

type ToolFunc func(map[string]any) (any, error)

type registeredTool struct {
	meta ToolMeta
	fn   ToolFunc
}

type Registry struct {
	mu       sync.Mutex
	order    []string
	tools    map[string]registeredTool
	rate     map[string][]time.Time
	audit    []AuditEntry
	approver func(string) bool
}

func NewRegistry() *Registry {
	return &Registry{
		tools: map[string]registeredTool{},
		rate:  map[string][]time.Time{},
	}
}

func (r *Registry) SetApprover(approver func(string) bool) {
	r.approver = approver
}

func (r *Registry) Register(meta ToolMeta, fn ToolFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[meta.Name]; !exists {
		r.order = append(r.order, meta.Name)
	}
	r.tools[meta.Name] = registeredTool{meta: meta, fn: fn}
	return nil
}

func (r *Registry) GetMeta(name string) (ToolMeta, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.tools[name]
	return entry.meta, ok
}

func (r *Registry) Has(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.tools[name]
	return ok
}

func (r *Registry) List() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.order...)
}

func (r *Registry) AvailableDescription(caller string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := []string{}
	for _, name := range r.order {
		entry := r.tools[name]
		if !entry.meta.Enabled {
			continue
		}
		if !allowedAgent(entry.meta, caller) {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s: %s [%s]", name, entry.meta.Description, entry.meta.RiskLevel))
	}
	if len(lines) == 0 {
		return "(no tools available)"
	}
	out := ""
	for index, line := range lines {
		if index > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}

func (r *Registry) ToOpenAITools(caller string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []map[string]any{}
	for _, name := range r.order {
		entry := r.tools[name]
		if !entry.meta.Enabled || !allowedAgent(entry.meta, caller) {
			continue
		}
		parameters := map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		}
		properties, _ := entry.meta.ParamSchema["properties"].(map[string]any)
		if len(properties) > 0 {
			cleaned := map[string]any{}
			for propName, propSchema := range properties {
				if schema, ok := propSchema.(map[string]any); ok {
					copied := map[string]any{}
					for key, value := range schema {
						if key != "default" {
							copied[key] = value
						}
					}
					cleaned[propName] = copied
				} else {
					cleaned[propName] = propSchema
				}
			}
			parameters["properties"] = cleaned
			if required, ok := entry.meta.ParamSchema["required"]; ok {
				parameters["required"] = required
			}
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        name,
				"description": entry.meta.Description,
				"parameters":  parameters,
			},
		})
	}
	return out
}

func (r *Registry) Invoke(name string, params map[string]any, caller string) (any, error) {
	r.mu.Lock()
	entry, ok := r.tools[name]
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("Tool '%s' not found in registry", name)
	}
	meta := entry.meta
	start := time.Now()
	hitlTriggered := false
	hitlDecision := ""
	status := "ok"
	gate := ""
	schemaValid := ""
	var invokeErr error
	var invokeResult any

	defer func() {
		if meta.AuditEnabled {
			errorText := ""
			if invokeErr != nil {
				errorText = invokeErr.Error()
			}
			var errorPtr *string
			if errorText != "" {
				errorPtr = &errorText
			}
			resultSummary := ""
			if invokeErr == nil {
				resultSummary = summarizeResult(invokeResult)
			}
			r.mu.Lock()
			r.audit = append(r.audit, AuditEntry{
				ToolName: name, Caller: caller, Params: serializeParams(params, 300),
				ResultSummary: resultSummary, DurationMS: float64(time.Since(start).Microseconds()) / 1000,
				HITLTriggered: hitlTriggered, Error: errorPtr,
				Timestamp:    float64(time.Now().UnixNano()) / 1e9,
				RiskLevel:    string(meta.RiskLevel),
				Status:       status,
				Gate:         gate,
				SchemaValid:  schemaValid,
				HITLDecision: hitlDecision,
			})
			r.mu.Unlock()
		}
	}()

	if !allowedAgent(meta, caller) {
		status, gate = "error", "rbac"
		invokeErr = fmt.Errorf("Agent '%s' is not allowed to call tool '%s' (allowed: %v)", caller, name, meta.AllowedAgents)
		return nil, invokeErr
	}
	if !meta.Enabled {
		status, gate = "error", "enabled"
		invokeErr = fmt.Errorf("Tool '%s' is disabled", name)
		return nil, invokeErr
	}
	schemaValid = "passed"
	if len(meta.ParamSchema) > 0 {
		if err := ValidateSchema(meta.ParamSchema, params); err != nil {
			status, gate, schemaValid = "error", "schema", "failed"
			invokeErr = err
			return nil, err
		}
	}
	if meta.RateLimitPerMin > 0 {
		if err := r.checkRate(name, meta.RateLimitPerMin); err != nil {
			status, gate = "error", "rate_limit"
			invokeErr = err
			return nil, err
		}
	}
	if meta.RequireHITL {
		hitlTriggered = true
		status, gate = "blocked", "hitl"
		if r.approver == nil {
			hitlDecision = "no_channel"
			return "[blocked] 该工具需要人工确认，但当前没有可用的确认通道", nil
		}
		summary := fmt.Sprintf("调用者: %s\n工具: %s\n风险: %s\n参数: %s",
			caller, name, meta.RiskLevel, serializeParams(params, 500))
		if !r.approver(summary) {
			hitlDecision = "user_denied"
			return "[blocked] 用户取消了该工具调用", nil
		}
		hitlDecision = "user_allowed"
	}

	timeout := time.Duration(meta.TimeoutSec) * time.Second
	if meta.TimeoutSec <= 0 {
		timeout = 30 * time.Second
	}
	type outcome struct {
		value    any
		err      error
		panicked bool
	}
	channel := make(chan outcome, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				channel <- outcome{err: fmt.Errorf("%v", recovered), panicked: true}
			}
		}()
		value, err := entry.fn(params)
		channel <- outcome{value: value, err: err}
	}()
	select {
	case result := <-channel:
		invokeErr = result.err
		if result.panicked {
			status, gate = "error", "panic"
		}
		if result.err != nil {
			status = "error"
			return nil, result.err
		}
		invokeResult = result.value
		return result.value, nil
	case <-time.After(timeout):
		status, gate = "error", "timeout"
		invokeErr = fmt.Errorf("Tool '%s' timed out after %ds", name, meta.TimeoutSec)
		return nil, invokeErr
	}
}

func (r *Registry) checkRate(name string, limit int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	entries := r.rate[name]
	kept := entries[:0]
	for _, entry := range entries {
		if entry.After(cutoff) {
			kept = append(kept, entry)
		}
	}
	if len(kept) >= limit {
		r.rate[name] = kept
		return fmt.Errorf("Rate limit exceeded for tool '%s': %d calls/minute", name, limit)
	}
	r.rate[name] = append(kept, now)
	return nil
}

func (r *Registry) AuditLog() []AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]AuditEntry(nil), r.audit...)
}

func allowedAgent(meta ToolMeta, caller string) bool {
	if meta.AllowedAgents == nil {
		return true
	}
	for _, agent := range meta.AllowedAgents {
		if agent == "*" || agent == caller {
			return true
		}
	}
	return false
}

func serializeParams(params map[string]any, limit int) string {
	redacted := redactSensitive(params)
	raw, err := json.Marshal(redacted)
	if err != nil {
		return ""
	}
	return truncateRunes(string(raw), limit)
}

const resultSummaryLimit = 300

func summarizeResult(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return truncateRunes(text, resultSummaryLimit)
	}
	raw, err := json.Marshal(redactSensitive(value))
	if err != nil {
		return truncateRunes(fmt.Sprintf("%v", value), resultSummaryLimit)
	}
	return truncateRunes(string(raw), resultSummaryLimit)
}

var sensitiveTokens = map[string]struct{}{
	"apikey": {}, "token": {}, "secret": {}, "password": {}, "authorization": {},
	"credential": {}, "auth": {}, "private": {}, "accesskey": {}, "sessionkey": {},
	"signingkey": {},
}

func redactSensitive(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			normalized := ""
			for _, ch := range key {
				switch ch {
				case '-', '_':
					continue
				default:
					normalized += string(ch)
				}
			}
			lower := ""
			for _, ch := range normalized {
				if ch >= 'A' && ch <= 'Z' {
					lower += string(ch + ('a' - 'A'))
				} else {
					lower += string(ch)
				}
			}
			if _, sensitive := sensitiveTokens[lower]; sensitive {
				out[key] = "[REDACTED]"
			} else {
				out[key] = redactSensitive(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = redactSensitive(v[i])
		}
		return out
	default:
		return value
	}
}

func (r *Registry) Restrict(names []string) {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	order := []string{}
	for _, name := range r.order {
		if allowed[name] {
			order = append(order, name)
			continue
		}
		delete(r.tools, name)
		delete(r.rate, name)
	}
	r.order = order
}
