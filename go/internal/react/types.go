package react

import (
	"time"

	"agentnexus/internal/domain"
)

type CallingStrategy int

const (
	StrategyNativeTools CallingStrategy = iota + 1
	StrategyJSONMode
	StrategyPromptJSON
	StrategyPlainText
)

func (s CallingStrategy) String() string {
	switch s {
	case StrategyNativeTools:
		return "NATIVE_TOOLS"
	case StrategyJSONMode:
		return "JSON_MODE"
	case StrategyPromptJSON:
		return "PROMPT_JSON"
	case StrategyPlainText:
		return "PLAIN_TEXT"
	default:
		return "UNKNOWN"
	}
}

type State int

const (
	StateInit State = iota
	StateAwaitModel
	StateExecuteTool
	StateRecover
	StateAnswer
	StateDone
)

func (s State) String() string {
	switch s {
	case StateInit:
		return "INIT"
	case StateAwaitModel:
		return "AWAIT_MODEL"
	case StateExecuteTool:
		return "EXECUTE_TOOL"
	case StateRecover:
		return "RECOVER"
	case StateAnswer:
		return "ANSWER"
	case StateDone:
		return "DONE"
	default:
		return "UNKNOWN"
	}
}

type EventType int

const (
	EventNone EventType = iota

	EventStart
	EventToolsRequested
	EventAnswerReady
	EventFault
	EventToolsDone
	EventRoundReady
	EventAbort
	EventAnswerVetoed
	EventToolDone
	EventToolStart
	EventStreamToken
	EventStreamReasoning
	EventAnswerThought
	EventLoopWarning
	EventBudgetReminder
	EventLLMCall
	EventDriftSignal
	EventCompaction
	EventMemoryRefresh
	EventAnswerFinalized
	EventSkillSelected
	EventSkillRecommended
	EventSkillLoaded
)

const (
	EventToolsFound            = EventToolsRequested
	EventClassifiedTool        = EventToolsRequested
	EventAllToolsDone          = EventToolsDone
	EventLLMParamsReady        = EventRoundReady
	EventRetriesLeft           = EventRoundReady
	EventDegraded              = EventRoundReady
	EventNoTools               = EventAnswerReady
	EventClassifiedAnswer      = EventAnswerReady
	EventFallbackText          = EventAnswerReady
	EventStopVetoed            = EventAnswerVetoed
	EventLLMError              = EventFault
	EventEmptyResponse         = EventFault
	EventParseError            = EventFault
	EventTruncatedResponse     = EventFault
	EventClassifiedError       = EventFault
	EventNoToolsNoText         = EventFault
	EventThoughtMissing        = EventFault
	EventRouteNative           = EventFault
	EventRouteJSON             = EventFault
	EventStrategyReady         = EventRoundReady
	EventNoRetries             = EventFault
	EventAnswerFinalizedSignal = EventAnswerFinalized
)

type RetryReason int

const (
	RetryEmptyResponse RetryReason = iota + 1
	RetryParseError
	RetryClassifyError
	RetryThoughtMissing
	RetryTruncated
)

type Event struct {
	Type      EventType      `json:"type"`
	Payload   map[string]any `json:"payload"`
	StepID    int            `json:"step_id"`
	Timestamp float64        `json:"timestamp"`
	Seq       int            `json:"seq"`
}

type Transition struct {
	State    State
	Event    EventType
	Next     State
	Handler  string
	HasEvent bool
}

type AgentStep struct {
	StepID            int               `json:"step_id"`
	StrategyUsed      CallingStrategy   `json:"strategy_used"`
	ReasoningContent  string            `json:"reasoning_content"`
	ReasoningStreamed bool              `json:"reasoning_streamed"`
	Content           string            `json:"content"`
	ToolCalls         []domain.ToolCall `json:"tool_calls"`
	ToolOutputs       []map[string]any  `json:"tool_outputs"`
	ErrorMessage      *string           `json:"error_message"`
}

func NewAgentStep(strategy CallingStrategy) AgentStep {
	if strategy == 0 {
		strategy = StrategyNativeTools
	}
	return AgentStep{StrategyUsed: strategy, ToolCalls: []domain.ToolCall{}, ToolOutputs: []map[string]any{}}
}

type RunState struct {
	Question         string
	CurrentStep      int
	JSONRetries      int
	Strategy         CallingStrategy
	MaxSteps         int
	MaxJSONRetries   int
	LoopWarnCount    int
	TokenBudget      *int
	TokenReminders   int
	StopVetoes       int
	CompletionStatus string
	CompletionReason string
	ThinkingEnabled  bool
	CancelChecker    func() bool
	PartialAnswer    string
}

type MemoryState struct {
	SessionCaps   *SessionCapabilityTracker
	MemoryManager any
	MemoryContext string
	ConvCtx       string
}

type ToolState struct {
	Tools               []map[string]any
	ToolsDesc           string
	PendingToolCalls    []domain.ToolCall
	LastSubagentPayload map[string]any
}

type Context struct {
	Run              RunState
	Memory           MemoryState
	Tool             ToolState
	Messages         []domain.Message
	Steps            []AgentStep
	TotalUsage       domain.Usage
	LastResponseText string
	LastReasoning    string
	LastAnswer       *string
	InitialCount     int
	EventSeq         int
	FatalError       string
	OnEmit           func(*Event, *State, *State)
}

func NewContext() *Context {
	return &Context{
		Run: RunState{
			Strategy:       StrategyPromptJSON,
			MaxJSONRetries: 2,
		},
		Steps: []AgentStep{},
	}
}

func (c *Context) NextSeq() int {
	c.EventSeq++
	return c.EventSeq
}

func (c *Context) Emit(eventType EventType, payload map[string]any) {
	if c.OnEmit == nil {
		return
	}
	event := &Event{
		Type:      eventType,
		Payload:   payload,
		StepID:    c.Run.CurrentStep,
		Timestamp: float64(time.Now().UnixNano()) / 1e9,
		Seq:       c.NextSeq(),
	}
	c.OnEmit(event, nil, nil)
}

type ReActResult struct {
	Status string
	Reason string
	Answer *string
	Steps  []AgentStep
}

type ModelDecision struct {
	Kind                  string
	ToolCalls             []domain.ToolCall
	Thought               string
	Text                  string
	Reason                RetryReason
	Detail                string
	FailPendingCalls      bool
	NoToolsNoText         bool
	RecoveredProtocolJSON bool
	PersistReasoning      string
	DisplayThought        string
}

type RecoverDecision struct {
	Kind   string
	Reason RetryReason
	Detail string
}

type ModelCapabilities struct {
	SupportsToolCalling       bool
	SupportsJSONMode          bool
	SupportsJSONSchema        bool
	SupportsThinking          bool
	SupportsParallelToolCalls bool
	SupportsSystemRole        bool
	SupportsVision            bool
	MaxContextTokens          int
	MaxOutputTokens           int
	ThinkingEffort            string
	FromDefaultFallback       bool
	ParallelExplicit          bool
	UnknownFeatures           map[string]struct{}
}

func DefaultCapabilities() ModelCapabilities {
	return ModelCapabilities{
		SupportsSystemRole:  true,
		MaxOutputTokens:     32768,
		ThinkingEffort:      "medium",
		FromDefaultFallback: true,
		UnknownFeatures:     map[string]struct{}{},
	}
}

func (c ModelCapabilities) Supports(feature string) bool {
	switch feature {
	case "tool_calling":
		return c.SupportsToolCalling
	case "json_mode":
		return c.SupportsJSONMode
	case "json_schema":
		return c.SupportsJSONSchema
	case "thinking":
		return c.SupportsThinking
	case "parallel_tool_calls":
		return c.SupportsParallelToolCalls
	case "vision":
		return c.SupportsVision
	case "system_role":
		return c.SupportsSystemRole
	default:
		return false
	}
}

func ProtocolAvailable(caps ModelCapabilities, feature string) bool {
	if caps.Supports(feature) {
		return true
	}
	_, unknown := caps.UnknownFeatures[feature]
	return unknown
}

type SessionCapabilityTracker struct {
	DisabledFeatures map[string]struct{}
	FailedCounts     map[string]int
}

func NewSessionCapabilityTracker() *SessionCapabilityTracker {
	return &SessionCapabilityTracker{
		DisabledFeatures: map[string]struct{}{},
		FailedCounts:     map[string]int{},
	}
}

func (t *SessionCapabilityTracker) MarkFailed(feature string, maxRetries int) bool {
	if t.FailedCounts == nil {
		t.FailedCounts = map[string]int{}
	}
	t.FailedCounts[feature]++
	if t.FailedCounts[feature] >= maxRetries {
		if t.DisabledFeatures == nil {
			t.DisabledFeatures = map[string]struct{}{}
		}
		t.DisabledFeatures[feature] = struct{}{}
		return true
	}
	return false
}

func (t *SessionCapabilityTracker) IsAvailable(feature string, baseSupport bool) bool {
	if t == nil {
		return baseSupport
	}
	if _, disabled := t.DisabledFeatures[feature]; disabled {
		return false
	}
	return baseSupport
}

func (t *SessionCapabilityTracker) Reset(feature string) {
	if t == nil {
		return
	}
	delete(t.DisabledFeatures, feature)
	delete(t.FailedCounts, feature)
}

func SelectStrategy(sessionCaps *SessionCapabilityTracker, caps ModelCapabilities) CallingStrategy {
	if sessionCaps.IsAvailable("tool_calling", ProtocolAvailable(caps, "tool_calling")) {
		return StrategyNativeTools
	}
	if sessionCaps.IsAvailable("json_mode", ProtocolAvailable(caps, "json_mode")) {
		return StrategyJSONMode
	}
	return StrategyPromptJSON
}
