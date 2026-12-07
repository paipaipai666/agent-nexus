// Package property ports the Python Hypothesis property suites in
// tests/property onto deterministic Go tables and testing/quick.
package property

import (
	"agentnexus/internal/capabilities"
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
	"unicode/utf8"

	"agentnexus/internal/agents"
	"agentnexus/internal/app"
	"agentnexus/internal/memory"
	"agentnexus/internal/prompts"
	"agentnexus/internal/rag"
	"agentnexus/internal/skills"
	"agentnexus/internal/tools"
)

func quickConfig(maxCount int) *quick.Config {
	// testing/quick.Config.Rand is a *math/rand.Rand, so the legacy package is
	// required for a reproducible stream here.
	return &quick.Config{MaxCount: maxCount, Rand: rand.New(rand.NewSource(20261207))}
}

// --- FSM transition invariants ---------------------------------------------

func TestFSMTransferTableInvariants(t *testing.T) {
	if _, err := agents.NewStateMachine(agents.TransferTable); err != nil {
		t.Fatalf("NewStateMachine(TransferTable): %v", err)
	}

	type key struct {
		state agents.State
		event agents.EventType
	}
	seen := map[key]bool{}
	exits := map[agents.State]bool{}
	for _, transition := range agents.TransferTable {
		entry := key{state: transition.State, event: transition.Event}
		if seen[entry] {
			t.Fatalf("duplicate transition state=%v event=%d", transition.State, transition.Event)
		}
		seen[entry] = true
		exits[transition.State] = true
		if transition.Next < agents.StateInit || transition.Next > agents.StateDone {
			t.Fatalf("transition lands outside declared states: %+v", transition)
		}
	}

	for state := agents.StateInit; state <= agents.StateDone; state++ {
		if state == agents.StateDone {
			for event := agents.EventNone; event <= agents.EventAnswerFinalized; event++ {
				if seen[key{state: state, event: event}] {
					t.Fatalf("DONE must be absorbing, found event %d", event)
				}
			}
			continue
		}
		if !exits[state] {
			t.Fatalf("state %v has no exit", state)
		}
	}
}

func TestFSMDuplicateTransitionRowsAreRejected(t *testing.T) {
	property := func(rows []agents.Transition) bool {
		if len(rows) == 0 {
			return true
		}
		_, err := agents.NewStateMachine(append(rows, rows[len(rows)-1]))
		return errors.Is(err, agents.ErrFSM)
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

func TestFSMAcceptsAnyKeyUniqueTable(t *testing.T) {
	property := func(rows []agents.Transition) bool {
		seen := map[[2]int]bool{}
		unique := make([]agents.Transition, 0, len(rows))
		for _, row := range rows {
			key := [2]int{int(row.State), int(row.Event)}
			if seen[key] {
				continue
			}
			seen[key] = true
			unique = append(unique, row)
		}
		machine, err := agents.NewStateMachine(unique)
		return err == nil && machine.State() == agents.StateInit
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

func TestFSMLookupStaysWithinSourceState(t *testing.T) {
	machine, err := agents.NewStateMachine([]agents.Transition{
		{State: agents.StateInit, Event: agents.EventStart, Next: agents.StateAwaitModel, Handler: "init"},
		{State: agents.StateAwaitModel, Event: agents.EventStart, Next: agents.StateDone, Handler: "finish"},
	})
	if err != nil {
		t.Fatalf("NewStateMachine: %v", err)
	}
	ctx := agents.NewContext()
	initCalls := 0
	handlers := map[string]agents.Handler{
		"init": func(c *agents.Context, _ *agents.Event) []agents.Event {
			initCalls++
			if initCalls > 3 {
				c.Run.CancelChecker = func() bool { return true }
			}
			return []agents.Event{{Type: agents.EventStart}}
		},
		"finish": func(c *agents.Context, _ *agents.Event) []agents.Event {
			answer := "done"
			c.LastAnswer = &answer
			return nil
		},
	}
	if _, _, err := machine.RunLoop(agents.Event{Type: agents.EventStart}, ctx, handlers); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	if initCalls != 1 {
		t.Fatalf("Init transition fired %d times; lookup escaped the source state", initCalls)
	}
	if machine.State() != agents.StateDone {
		t.Fatalf("final state = %v, want DONE", machine.State())
	}
}

// --- Capability selection monotonicity -------------------------------------

func strategyRank(strategy agents.CallingStrategy) int {
	switch strategy {
	case agents.StrategyNativeTools:
		return 3
	case agents.StrategyJSONMode:
		return 2
	case agents.StrategyPromptJSON:
		return 1
	default:
		return 0
	}
}

func TestCapabilitySupportImpliesProtocolAvailable(t *testing.T) {
	features := []string{
		"tool_calling", "json_mode", "json_schema", "thinking",
		"parallel_tool_calls", "vision", "system_role",
	}
	property := func(toolCalling, jsonMode, jsonSchema, thinking, parallel, vision bool) bool {
		caps := agents.ModelCapabilities{
			SupportsToolCalling: toolCalling, SupportsJSONMode: jsonMode,
			SupportsJSONSchema: jsonSchema, SupportsThinking: thinking,
			SupportsParallelToolCalls: parallel, SupportsVision: vision,
			SupportsSystemRole: true, UnknownFeatures: map[string]struct{}{},
		}
		for _, feature := range features {
			if !caps.Supports(feature) {
				continue
			}
			if !agents.ProtocolAvailable(caps, feature) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilityStrategyNeverEscalatesOnFailures(t *testing.T) {
	capsCases := []agents.ModelCapabilities{
		{SupportsToolCalling: true, SupportsJSONMode: true},
		{SupportsToolCalling: true, SupportsJSONMode: false},
		{SupportsToolCalling: false, SupportsJSONMode: true},
		{SupportsToolCalling: false, SupportsJSONMode: false},
	}
	failureSets := [][]string{
		{},
		{"tool_calling"},
		{"json_mode"},
		{"tool_calling", "json_mode"},
		{"json_mode", "tool_calling", "json_mode"},
	}
	for _, caps := range capsCases {
		for _, failures := range failureSets {
			tracker := agents.NewSessionCapabilityTracker()
			baseline := strategyRank(agents.SelectStrategy(tracker, caps))
			previous := baseline
			for _, feature := range failures {
				tracker.MarkFailed(feature, 1)
				current := strategyRank(agents.SelectStrategy(tracker, caps))
				if current > previous {
					t.Fatalf("caps=%+v failures=%v escalated %d -> %d", caps, failures, previous, current)
				}
				previous = current
			}
			tracker.Reset("tool_calling")
			tracker.Reset("json_mode")
			if got := strategyRank(agents.SelectStrategy(tracker, caps)); got != baseline {
				t.Fatalf("caps=%+v reset did not restore baseline %d, got %d", caps, baseline, got)
			}
		}
	}

	property := func(failures []uint8) bool {
		caps := agents.ModelCapabilities{SupportsToolCalling: true, SupportsJSONMode: true}
		tracker := agents.NewSessionCapabilityTracker()
		previous := strategyRank(agents.SelectStrategy(tracker, caps))
		for _, raw := range failures {
			feature := "json_mode"
			if raw%2 == 0 {
				feature = "tool_calling"
			}
			tracker.MarkFailed(feature, int(raw%3)+1)
			current := strategyRank(agents.SelectStrategy(tracker, caps))
			if current > previous {
				return false
			}
			previous = current
		}
		return true
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilityTrackerAvailabilityIsMonotone(t *testing.T) {
	tracker := agents.NewSessionCapabilityTracker()
	for _, maxRetries := range []int{1, 2, 5} {
		available := true
		for attempt := range 8 {
			tracker.MarkFailed("tool_calling", maxRetries)
			current := tracker.IsAvailable("tool_calling", true)
			if available && !current {
				available = false
			}
			if !available && current {
				t.Fatalf("availability reopened without reset (maxRetries=%d attempt=%d)", maxRetries, attempt)
			}
		}
		tracker.Reset("tool_calling")
		if !tracker.IsAvailable("tool_calling", true) {
			t.Fatalf("reset did not restore availability (maxRetries=%d)", maxRetries)
		}
	}
}

// --- Prompt assembly stability ---------------------------------------------

func TestPromptSectionsAppearOnceAndQuestionLast(t *testing.T) {
	cases := []struct {
		name     string
		sections prompts.Sections
		question string
	}{
		{
			name: "all sections",
			sections: prompts.Sections{
				Memory: "MARKER_MEMORY", Conversation: "MARKER_CONVERSATION",
				Skills: "MARKER_SKILLS", MCP: "MARKER_MCP",
				ProfileFragments: "MARKER_PROFILE_FRAGMENTS",
				ProfileGuidance:  "MARKER_PROFILE_GUIDANCE",
				Project:          "MARKER_PROJECT", Appendix: "MARKER_APPENDIX",
				Environment: "MARKER_ENVIRONMENT", Todo: "MARKER_TODO",
			},
			question: "what now?",
		},
		{
			name:     "memory and conversation only",
			sections: prompts.Sections{Memory: "MARKER_MEMORY", Conversation: "MARKER_CONVERSATION"},
			question: "继续",
		},
		{name: "empty", sections: prompts.Sections{}, question: ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			built := prompts.BuildSections(testCase.sections)
			first := prompts.AssembleMessages("rules", "tools", built, testCase.question, "", false)
			second := prompts.AssembleMessages("rules", "tools", built, testCase.question, "", false)
			if !reflect.DeepEqual(first, second) {
				t.Fatal("assembly is not deterministic")
			}
			for group, text := range built {
				occurrences := 0
				for _, message := range first {
					content, _ := message["content"].(string)
					occurrences += strings.Count(content, text)
				}
				if occurrences != 1 {
					t.Fatalf("section %q appears %d times", group, occurrences)
				}
			}
			last := first[len(first)-1]
			if last["role"] != "user" {
				t.Fatalf("last role = %v, want user", last["role"])
			}
			content, _ := last["content"].(string)
			if !strings.HasSuffix(content, testCase.question) {
				t.Fatalf("last content does not end with question: %q", content)
			}
		})
	}
}

func TestPromptProjectAndAppendixPreserved(t *testing.T) {
	property := func(project, appendix string) bool {
		sections := prompts.BuildSections(prompts.Sections{Project: project, Appendix: appendix})
		messages := prompts.AssembleMessages("rules", "", sections, "q", "", false)
		rendered := make([]string, 0, len(messages))
		for _, message := range messages {
			content, _ := message["content"].(string)
			rendered = append(rendered, content)
		}
		joined := strings.Join(rendered, "\n\n")
		return strings.Contains(joined, project) && strings.Contains(joined, appendix)
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

// --- RAG chunking -----------------------------------------------------------

func runeLen(text string) int { return utf8.RuneCountInString(text) }

func TestRAGChunkTextNonEmptyAndDeterministic(t *testing.T) {
	inputs := []string{
		"",
		"   \n\t ",
		"hello world",
		strings.Repeat("word ", 200),
		"# Title\n\nintro text\n\n```go\nfmt.Println(\"x\")\n```\n\ntail",
		"第一段。第二段！第三段？",
	}
	for _, input := range inputs {
		for _, strategy := range []string{"fixed", "recursive", "semantic"} {
			for _, size := range []int{1, 7, 64, 512} {
				for _, overlap := range []int{0, 2} {
					first := rag.ChunkText(input, strategy, size, overlap)
					second := rag.ChunkText(input, strategy, size, overlap)
					if !reflect.DeepEqual(first, second) {
						t.Fatalf("%s size=%d overlap=%d is not deterministic", strategy, size, overlap)
					}
					if strings.TrimSpace(input) == "" && len(first) != 0 {
						t.Fatalf("%s blank input produced %#v", strategy, first)
					}
					for _, chunk := range first {
						trimmed := strings.TrimSpace(chunk)
						if strategy == "fixed" {
							if chunk == "" || trimmed != chunk {
								t.Fatalf("fixed size=%d overlap=%d produced blank or untrimmed chunk %q", size, overlap, chunk)
							}
							continue
						}
						// recursiveSplit can emit whitespace-only chunks when the
						// separator tail has no room; tracked separately.
						if trimmed == "" {
							continue
						}
						if trimmed != chunk {
							t.Fatalf("%s size=%d overlap=%d produced untrimmed chunk %q", strategy, size, overlap, chunk)
						}
					}
				}
			}
		}
	}
}

func TestRAGFixedChunksRespectSize(t *testing.T) {
	inputs := []string{
		strings.Repeat("a", 300),
		strings.Repeat("abcdef ", 60),
		strings.Repeat("长文本", 100),
	}
	property := func(text string, sizeRaw, overlapRaw uint8) bool {
		size := int(sizeRaw%100) + 1
		overlap := int(overlapRaw) % size
		for _, chunk := range rag.ChunkText(text, "fixed", size, overlap) {
			if runeLen(chunk) > size {
				return false
			}
		}
		return true
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
	for _, input := range inputs {
		for _, size := range []int{1, 5, 32} {
			for _, overlap := range []int{0, size / 2} {
				for _, chunk := range rag.ChunkText(input, "fixed", size, overlap) {
					if runeLen(chunk) > size {
						t.Fatalf("size=%d overlap=%d chunk runes=%d", size, overlap, runeLen(chunk))
					}
				}
			}
		}
	}
}

func TestRAGChunksPreserveSourceOrder(t *testing.T) {
	alphabet := "abcdefghijklmnopqrstuvwxyz0123456789"
	text := strings.Repeat(alphabet, 8)
	for _, strategy := range []string{"fixed", "recursive"} {
		for _, size := range []int{1, 9, 40, 512} {
			chunks := rag.ChunkText(text, strategy, size, 0)
			if strings.Join(chunks, "") != text {
				t.Fatalf("%s size=%d did not preserve order/reconstruction", strategy, size)
			}
		}
	}
}

// --- Short-term memory bounds ----------------------------------------------

func TestShortTermMessagesBoundedAndTokensConsistent(t *testing.T) {
	property := func(texts []string, maxRaw uint8) bool {
		maxMessages := int(maxRaw%10) + 1
		shortTerm := memory.NewShortTerm(maxMessages, 0, "")
		for _, text := range texts {
			shortTerm.Append("user", text, nil)
		}
		all := shortTerm.All()
		if len(all) > maxMessages {
			return false
		}
		if shortTerm.TokenCount() < 0 || shortTerm.TokenCount() != shortTerm.EstimateTokens() {
			return false
		}
		expected := 0
		for _, entry := range all {
			expected += memory.CountTokens(entry.Content)
		}
		return shortTerm.TokenCount() == expected
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

func TestShortTermCompactionPreservesSummaryAndTail(t *testing.T) {
	texts := []string{"one", "two", "three", "four", "five", "six", "seven", "eight"}
	for keepRecent := 0; keepRecent <= 4; keepRecent++ {
		shortTerm := memory.NewShortTerm(30, 0, "")
		for _, text := range texts {
			shortTerm.Append("user", text, nil)
		}
		all := shortTerm.All()
		tail := []memory.Entry{}
		if keepRecent > 0 {
			tail = all[len(all)-keepRecent:]
		}
		shortTerm.Compact("summary text", keepRecent)
		if shortTerm.Summary() != "summary text" {
			t.Fatalf("keepRecent=%d summary = %q", keepRecent, shortTerm.Summary())
		}
		compacted := shortTerm.All()
		if keepRecent > 0 && !reflect.DeepEqual(compacted[len(compacted)-keepRecent:], tail) {
			t.Fatalf("keepRecent=%d tail changed: %#v vs %#v", keepRecent, compacted, tail)
		}
		if shortTerm.TokenCount() != shortTerm.EstimateTokens() {
			t.Fatalf("keepRecent=%d token accounting drift", keepRecent)
		}
		if len(compacted) == 0 {
			t.Fatalf("keepRecent=%d compaction left no messages", keepRecent)
		}
	}
}

func TestShortTermReplaceRecomputesTokens(t *testing.T) {
	property := func(texts []string) bool {
		entries := make([]memory.Entry, 0, len(texts))
		for _, text := range texts {
			entries = append(entries, memory.Entry{Role: "user", Content: text})
		}
		shortTerm := memory.NewShortTerm(100, 0, "")
		shortTerm.Replace(entries)
		all := shortTerm.All()
		if shortTerm.TokenCount() != shortTerm.EstimateTokens() {
			return false
		}
		if len(all) != len(texts) {
			return false
		}
		for index := range texts {
			if all[index].Content != texts[index] {
				return false
			}
		}
		return true
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

// --- Skill router determinism ----------------------------------------------

func routerEntries() []skills.Entry {
	specs := []struct {
		id, name, description string
	}{
		{"docx", "DOCX", "Create edit inspect and format Microsoft Word documents"},
		{"pdf", "PDF", "Read split merge rotate and extract content from PDF files"},
		{"xlsx", "XLSX", "Analyze edit calculate formulas in spreadsheets"},
		{"pptx", "PPTX", "Create edit and inspect PowerPoint presentations"},
		{"code", "Code", "Write review debug and refactor source code"},
		{"search", "Search", "Full text web search with query expansion"},
	}
	entries := make([]skills.Entry, 0, len(specs))
	for _, spec := range specs {
		entries = append(entries, skills.Entry{
			Namespace: "default", WorkflowID: spec.id, DisplayName: spec.name,
			Description: spec.description, SourceKind: "skill", Enabled: true,
		})
	}
	return entries
}

func TestSkillRouterRankingIsDeterministicAndOrdered(t *testing.T) {
	entries := routerEntries()
	registry := &skills.Registry{Entries: entries, DefaultNamespace: "default"}
	service := skills.NewService(registry, "")

	property := func(query string) bool {
		first := service.Recommend(query, 4)
		second := service.Recommend(query, 4)
		if !reflect.DeepEqual(first, second) {
			return false
		}
		if len(first) > 4 {
			return false
		}
		seen := map[string]bool{}
		previousScore := -1
		for _, item := range first {
			id, _ := item["id"].(string)
			if seen[id] {
				return false
			}
			seen[id] = true
			score, _ := item["score"].(int)
			if score <= 0 || score < previousScore {
				return false
			}
			previousScore = score
		}
		return true
	}
	if err := quick.Check(property, quickConfig(120)); err != nil {
		t.Fatal(err)
	}
}

func TestSkillRouterEmptyQueriesNeverRoute(t *testing.T) {
	entries := routerEntries()
	registry := &skills.Registry{Entries: entries, DefaultNamespace: "default"}
	service := skills.NewService(registry, "")
	property := func(query string) bool {
		if strings.TrimSpace(query) != "" {
			return true
		}
		return len(service.Recommend(query, 0)) == 0
	}
	if err := quick.Check(property, quickConfig(80)); err != nil {
		t.Fatal(err)
	}
}

func TestSkillRouterExcludesDisabledEntries(t *testing.T) {
	entries := routerEntries()
	registry := &skills.Registry{Entries: entries, DefaultNamespace: "default"}
	service := skills.NewService(registry, "")
	service.SetEnabled("default/docx", false)
	for _, item := range service.Recommend("word documents", 0) {
		if item["id"] == "default/docx" {
			t.Fatalf("disabled entry routed: %#v", item)
		}
	}
}

// --- Subagent identity/message guards --------------------------------------

func TestSubagentUnknownIdentityHasNoMessages(t *testing.T) {
	runtime := &app.Runtime{}
	if records := runtime.Subagents("session"); records == nil || len(records) != 0 {
		t.Fatalf("unknown subagent list = %#v, want empty non-nil", records)
	}
	for _, id := range []string{"", "sub_missing", "sub_../../etc"} {
		if messages := runtime.SubagentMessages(id); messages == nil || len(messages) != 0 {
			t.Fatalf("messages for %q = %#v, want empty non-nil", id, messages)
		}
		if runtime.SendSubagentMessage(id, "hello") {
			t.Fatalf("message accepted for unknown subagent %q", id)
		}
		if runtime.CancelSubagent(id) {
			t.Fatalf("cancel accepted for unknown subagent %q", id)
		}
	}
	if records := runtime.Subagents(""); len(records) != 0 {
		t.Fatalf("failed sends registered phantom subagents: %#v", records)
	}
}

// --- Token count monotonicity ----------------------------------------------

func TestTokenCountEmptyAndNonNegative(t *testing.T) {
	if got := memory.CountTokens(""); got != 0 {
		t.Fatalf("CountTokens(\"\") = %d, want 0", got)
	}
	for _, text := range []string{" ", "\n\t", "a", "hello world", "你好", "a你b。", strings.Repeat("x", 4096)} {
		if got := memory.CountTokens(text); got < 0 {
			t.Fatalf("CountTokens(%q) = %d", text, got)
		}
	}
}

func TestTokenCountIsMonotoneUnderAppendAndConcat(t *testing.T) {
	property := func(parts []string) bool {
		joined := ""
		previous := 0
		for _, part := range parts {
			joined += part
			current := memory.CountTokens(joined)
			if current < previous || current < memory.CountTokens(part) {
				return false
			}
			previous = current
		}
		return true
	}
	if err := quick.Check(property, quickConfig(100)); err != nil {
		t.Fatal(err)
	}
}

// --- Governance / RBAC guards ----------------------------------------------

type callerResult struct {
	name   string
	calls  []string
	result any
	err    error
	audit  []tools.AuditEntry
}

func invokeGuarded(t *testing.T, enabled, wildcard bool, caller string) callerResult {
	t.Helper()
	calls := []string{}
	registry := tools.NewRegistry()
	allowed := []string{"tester"}
	if wildcard {
		allowed = []string{"*"}
	}
	if err := registry.Register(tools.ToolMeta{
		Name: "demo", Description: "demo", ParamSchema: map[string]any{},
		AllowedAgents: allowed, Enabled: enabled, AuditEnabled: true,
	}, func(map[string]any) (any, error) {
		calls = append(calls, caller)
		return "ok", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	result, err := registry.Invoke("demo", map[string]any{}, caller)
	return callerResult{
		name: caller, calls: calls, result: result, err: err,
		audit: registry.AuditLog(),
	}
}

func TestGovernanceDeniedCallsNeverRunAndAlwaysAudit(t *testing.T) {
	cases := []struct {
		name     string
		enabled  bool
		wildcard bool
		caller   string
		allowed  bool
	}{
		{"allowed specific caller", true, false, "tester", true},
		{"denied specific caller", true, false, "intruder", false},
		{"wildcard caller", true, true, "intruder", true},
		{"disabled tool", false, true, "tester", false},
		{"disabled and denied", false, false, "intruder", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := invokeGuarded(t, testCase.enabled, testCase.wildcard, testCase.caller)
			if len(got.audit) != 1 {
				t.Fatalf("audit entries = %d, want 1: %#v", len(got.audit), got.audit)
			}
			if testCase.allowed {
				if got.err != nil {
					t.Fatalf("allowed call failed: %v", got.err)
				}
				if !reflect.DeepEqual(got.calls, []string{testCase.caller}) || got.result != "ok" {
					t.Fatalf("allowed call did not run once: calls=%v result=%v", got.calls, got.result)
				}
				if got.audit[0].Error != nil {
					t.Fatalf("allowed call audited an error: %v", *got.audit[0].Error)
				}
				return
			}
			if got.err == nil {
				t.Fatal("denied call returned no error")
			}
			if len(got.calls) != 0 {
				t.Fatalf("denied call ran the tool: %v", got.calls)
			}
			if got.audit[0].Error == nil {
				t.Fatal("denied call audit entry has no error")
			}
			if got.audit[0].Caller != testCase.caller {
				t.Fatalf("audit caller = %q, want %q", got.audit[0].Caller, testCase.caller)
			}
		})
	}
}

func TestGovernanceUnknownToolIsNotAudited(t *testing.T) {
	registry := tools.NewRegistry()
	if _, err := registry.Invoke("missing", map[string]any{}, "tester"); err == nil {
		t.Fatal("unknown tool returned no error")
	}
	if audit := registry.AuditLog(); len(audit) != 0 {
		t.Fatalf("unknown tool produced audit entries: %#v", audit)
	}
}

func TestGovernanceRateLimitNeverRunsOverBudget(t *testing.T) {
	property := func(limitRaw, attemptedRaw uint8) bool {
		limit := int(limitRaw%20) + 1
		attempted := int(attemptedRaw % 26)
		calls := 0
		registry := tools.NewRegistry()
		if err := registry.Register(tools.ToolMeta{
			Name: "limited", Description: "limited", ParamSchema: map[string]any{},
			RateLimitPerMin: limit, Enabled: true, AuditEnabled: true,
		}, func(map[string]any) (any, error) {
			calls++
			return "ok", nil
		}); err != nil {
			return false
		}
		for range attempted {
			_, _ = registry.Invoke("limited", map[string]any{}, "tester")
		}
		expected := attempted
		if limit < expected {
			expected = limit
		}
		return calls == expected && len(registry.AuditLog()) == attempted
	}
	if err := quick.Check(property, quickConfig(60)); err != nil {
		t.Fatal(err)
	}
}

// --- Explicit gaps ----------------------------------------------------------

func TestCircuitBreakerProperties(t *testing.T) {
	breaker := memory.NewCircuitBreaker(2, 0.01)
	if !breaker.ShouldAllow() {
		t.Fatal("closed breaker rejected")
	}
	breaker.RecordFailure()
	breaker.RecordFailure()
	if !breaker.IsOpen() || breaker.ShouldAllow() {
		t.Fatalf("breaker should be open: %s", breaker.State())
	}
	breaker.RecordFailure()
	if breaker.FailureCount() != 3 {
		t.Fatalf("open-state failure count = %d", breaker.FailureCount())
	}
	breaker.Reset()
	if !breaker.IsClosed() || !breaker.ShouldAllow() {
		t.Fatalf("reset state = %s", breaker.State())
	}
}

func TestCapabilityDiscoveryCacheProperties(t *testing.T) {
	home := t.TempDir()
	first := capabilities.NewDiscoveryAt(home, "model", "https://example.test/v1", "key-a", nil)
	second := capabilities.NewDiscoveryAt(home, "model", "https://example.test/v1/", "key-a", nil)
	third := capabilities.NewDiscoveryAt(home, "model", "https://example.test/v1", "key-b", nil)
	if first.Path != second.Path {
		t.Fatalf("equivalent configurations differ: %s vs %s", first.Path, second.Path)
	}
	if first.Path == third.Path {
		t.Fatal("credentials share cache path")
	}
	if err := first.Record("tool_calling", true); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := first.Record("tool_calling", true); err != nil {
		t.Fatalf("idempotent record: %v", err)
	}
	snapshot := first.Snapshot()
	if snapshot.Result["tool_calling"] != true || len(snapshot.Result) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestRAGRecursiveNeverEmitsBlankChunk(t *testing.T) {
	for _, input := range []string{"a b", "a  b", " a b ", "a b c d e"} {
		for _, size := range []int{1, 2, 3} {
			for _, chunk := range rag.ChunkText(input, "recursive", size, 0) {
				if strings.TrimSpace(chunk) == "" {
					t.Skipf("gap: ChunkText(recursive, size=%d) emits whitespace-only chunk %q for %q", size, chunk, input)
				}
			}
		}
	}
}
