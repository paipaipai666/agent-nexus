package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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
	Availability    func() error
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
	meta   ToolMeta
	fn     ToolFunc
	review func(map[string]any) (string, error)
}

type Registry struct {
	mu       sync.Mutex
	order    []string
	tools    map[string]registeredTool
	rate     map[string][]time.Time
	audit    *auditHistory
	approver func(string) ApprovalDecision
}

func NewRegistry() *Registry {
	return newRegistry(&auditHistory{})
}

func NewSessionRegistry() *Registry {
	return newRegistry(&auditHistory{metadataOnly: true})
}

func (r *Registry) NewChildRegistry() *Registry {
	return newRegistry(r.audit)
}

func newRegistry(history *auditHistory) *Registry {
	return &Registry{
		audit: history,
		tools: map[string]registeredTool{},
		rate:  map[string][]time.Time{},
	}
}

type ApprovalDecision string

const (
	ApprovalAllowed   ApprovalDecision = "user_allowed"
	ApprovalDenied    ApprovalDecision = "user_denied"
	ApprovalMissing   ApprovalDecision = "no_channel"
	ApprovalCancelled ApprovalDecision = "cancelled"
	ApprovalTimedOut  ApprovalDecision = "timeout"
)

func (r *Registry) SetApprover(approver func(string) bool) {
	if approver == nil {
		r.SetApprovalHandler(nil)
		return
	}
	r.SetApprovalHandler(func(summary string) ApprovalDecision {
		if approver(summary) {
			return ApprovalAllowed
		}
		return ApprovalDenied
	})
}

func (r *Registry) SetApprovalHandler(approver func(string) ApprovalDecision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.approver = approver
}

func (r *Registry) Register(meta ToolMeta, fn ToolFunc) error {
	return r.register(registeredTool{meta: meta, fn: fn})
}

func (r *Registry) RegisterWithReview(meta ToolMeta, review func(map[string]any) (string, error), fn ToolFunc) error {
	if review == nil {
		return fmt.Errorf("missing review for tool %q", meta.Name)
	}
	meta.RequireHITL = true
	return r.register(registeredTool{meta: meta, fn: fn, review: review})
}

func (r *Registry) register(entry registeredTool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := entry.meta.Name
	if _, exists := r.tools[name]; !exists {
		r.order = append(r.order, name)
	}
	r.tools[name] = entry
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

func (m ToolMeta) available() bool {
	return m.Enabled && (m.Availability == nil || m.Availability() == nil)
}

func (r *Registry) AvailableDescription(caller string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := []string{}
	for _, name := range r.order {
		entry := r.tools[name]
		if !entry.meta.available() {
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
		if !entry.meta.available() || !allowedAgent(entry.meta, caller) {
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

type approvalBlocked string

func (e approvalBlocked) Error() string { return string(e) }

func (r *Registry) Invoke(name string, params map[string]any, caller string) (any, error) {
	value, err := r.InvokeContext(context.Background(), name, params, caller)
	if blocked, ok := err.(approvalBlocked); ok {
		return blocked.Error(), nil
	}
	return value, err
}

func (r *Registry) InvokeContext(ctx context.Context, name string, params map[string]any, caller string) (value any, err error) {
	r.mu.Lock()
	entry, ok := r.tools[name]
	approver := r.approver
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("Tool '%s' not found in registry", name)
	}
	meta := entry.meta
	audit := AuditEntry{ToolName: name, Caller: caller, RiskLevel: string(meta.RiskLevel), Status: "ok"}
	if meta.AuditEnabled {
		start := time.Now()
		if r.audit.metadataOnly || entry.review != nil {
			audit.Params = hiddenAuditText
		} else {
			audit.Params = serializeParams(params, 300)
		}
		defer func() { r.audit.record(audit, start, value, err) }()
	}
	if err := r.authorize(ctx, entry, params, caller, approver, &audit); err != nil {
		return nil, err
	}
	if err := checkCancellation(ctx, &audit); err != nil {
		return nil, err
	}
	value, err = entry.execute(params, &audit)
	if err == nil && meta.SourceType == "builtin" {
		err = builtinResultError(name, value)
	}
	return value, err
}

func builtinResultError(name string, value any) error {
	text, _ := value.(string)
	switch name {
	case "file_write":
		if result, ok := value.(map[string]any); ok && result["status"] == "error" {
			return ToolError{Code: ToolExecutionFailed, Message: fmt.Sprint(result["message"])}
		}
	case "file_read", "file_list", "grep_search", "shell_exec":
		if strings.HasPrefix(text, "错误:") || strings.HasPrefix(text, "[blocked]") {
			return fmt.Errorf("%s", text)
		}
		if name == "shell_exec" {
			if i := strings.LastIndex(text, "\nexit_code: "); i >= 0 && strings.TrimSpace(text[i:]) != "exit_code: 0" {
				return fmt.Errorf("%s", text)
			}
		}
	}
	return nil
}

func checkCancellation(ctx context.Context, audit *AuditEntry) error {
	if err := ctx.Err(); err != nil {
		audit.Gate = "cancelled"
		return fmt.Errorf("[CANCELLED] 工具调用已取消: %w", err)
	}
	return nil
}

func (r *Registry) authorize(ctx context.Context, entry registeredTool, params map[string]any, caller string, approver func(string) ApprovalDecision, audit *AuditEntry) error {
	meta := entry.meta
	if !allowedAgent(meta, caller) {
		audit.Gate = "rbac"
		return fmt.Errorf("Agent '%s' is not allowed to call tool '%s' (allowed: %v)", caller, meta.Name, meta.AllowedAgents)
	}
	if !meta.Enabled {
		audit.Gate = "enabled"
		return fmt.Errorf("Tool '%s' is disabled", meta.Name)
	}
	if meta.Availability != nil {
		if err := meta.Availability(); err != nil {
			audit.Gate = "availability"
			return err
		}
	}
	if len(meta.ParamSchema) > 0 {
		if err := ValidateSchema(meta.ParamSchema, params); err != nil {
			audit.Gate, audit.SchemaValid = "schema", "failed"
			return err
		}
	}
	audit.SchemaValid = "passed"
	if err := checkCancellation(ctx, audit); err != nil {
		return err
	}
	if meta.RateLimitPerMin > 0 {
		if err := r.checkRate(meta.Name, meta.RateLimitPerMin); err != nil {
			audit.Gate = "rate_limit"
			return err
		}
	}
	if !meta.RequireHITL {
		return nil
	}
	return entry.confirm(ctx, params, caller, approver, audit)
}

func (entry registeredTool) confirm(ctx context.Context, params map[string]any, caller string, approver func(string) ApprovalDecision, audit *AuditEntry) error {
	meta := entry.meta
	var summary string
	if entry.review != nil {
		text, err := entry.review(params)
		if err != nil {
			audit.Gate = "review"
			return err
		}
		summary = text
	} else {
		summary = fmt.Sprintf("调用者: %s\n工具: %s\n风险: %s\n参数: %s",
			caller, meta.Name, meta.RiskLevel, serializeParams(params, 500))
	}
	audit.HITLTriggered = true
	decision := ApprovalMissing
	if approver != nil {
		decision = approver(summary)
	}
	audit.HITLDecision = string(decision)
	if decision == ApprovalAllowed {
		return nil
	}
	if err := checkCancellation(ctx, audit); err != nil {
		audit.HITLDecision = string(ApprovalCancelled)
		return err
	}
	audit.Status, audit.Gate = "blocked", "hitl"
	switch decision {
	case ApprovalDenied:
		return approvalBlocked("[blocked] 用户取消了该工具调用")
	case ApprovalTimedOut:
		return approvalBlocked("[blocked] 人工确认已超时，工具未执行")
	case ApprovalCancelled:
		return approvalBlocked("[CANCELLED] 工具调用已取消")
	default:
		audit.HITLDecision = string(ApprovalMissing)
		return approvalBlocked("[blocked] 该工具需要人工确认，但当前没有可用的确认通道")
	}
}

func (entry registeredTool) execute(params map[string]any, audit *AuditEntry) (any, error) {
	meta := entry.meta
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
		if result.panicked {
			audit.Gate = "panic"
		}
		if result.err != nil {
			return nil, result.err
		}
		return result.value, nil
	case <-time.After(timeout):
		audit.Gate = "timeout"
		return nil, fmt.Errorf("Tool '%s' timed out after %ds", meta.Name, int(timeout/time.Second))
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
