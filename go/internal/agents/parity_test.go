package agents

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"agentnexus/internal/domain"
	"agentnexus/internal/jsonx"
)

type fixtureDocument struct {
	Split []struct {
		Input   string `json:"input"`
		Thought string `json:"thought"`
		Answer  string `json:"answer"`
	} `json:"split"`
	Visible []struct {
		Response  string `json:"response"`
		Reasoning string `json:"reasoning"`
		Expected  string `json:"expected"`
	} `json:"visible"`
	Native []struct {
		Input struct {
			ResponseText  string `json:"response_text"`
			ReasoningText string `json:"reasoning_text"`
			ToolCalls     []struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"tool_calls"`
			Truncated bool `json:"truncated"`
			Streamed  bool `json:"streamed"`
		} `json:"input"`
		Expected  map[string]any `json:"expected"`
		Exception string         `json:"exception"`
	} `json:"native"`
	JSON []struct {
		Input     string         `json:"input"`
		Truncated bool           `json:"truncated"`
		Expected  map[string]any `json:"expected"`
	} `json:"json"`
	Strategy []struct {
		Tool     bool     `json:"tool"`
		JSONMode bool     `json:"json_mode"`
		Unknown  []string `json:"unknown"`
		Failed   []string `json:"failed"`
		Expected string   `json:"expected"`
	} `json:"strategy"`
}

func loadDecisionsFixture(t *testing.T) fixtureDocument {
	t.Helper()
	raw, err := os.ReadFile("../../../parity/fixtures/decisions.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var document fixtureDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return document
}

func decisionToMap(decision ModelDecision) map[string]any {
	out := map[string]any{"kind": decision.Kind}
	if len(decision.ToolCalls) > 0 {
		calls := make([]any, 0, len(decision.ToolCalls))
		for _, call := range decision.ToolCalls {
			calls = append(calls, map[string]any{
				"name":      call.Name,
				"arguments": call.Arguments,
			})
		}
		out["tool_calls"] = calls
	}
	if decision.Thought != "" {
		out["thought"] = decision.Thought
	}
	if decision.Text != "" {
		out["text"] = decision.Text
	}
	if decision.Detail != "" {
		out["detail"] = decision.Detail
	}
	if decision.FailPendingCalls {
		out["fail_pending_calls"] = true
	}
	if decision.NoToolsNoText {
		out["no_tools_no_text"] = true
	}
	if decision.RecoveredProtocolJSON {
		out["recovered_protocol_json"] = true
	}
	if decision.PersistReasoning != "" {
		out["persist_reasoning"] = decision.PersistReasoning
	}
	if decision.DisplayThought != "" {
		out["display_thought"] = decision.DisplayThought
	}
	switch decision.Reason {
	case RetryEmptyResponse:
		out["reason"] = "EMPTY_RESPONSE"
	case RetryParseError:
		out["reason"] = "PARSE_ERROR"
	case RetryClassifyError:
		out["reason"] = "CLASSIFY_ERROR"
	case RetryThoughtMissing:
		out["reason"] = "THOUGHT_MISSING"
	case RetryTruncated:
		out["reason"] = "TRUNCATED"
	}
	return out
}

func normalizeJSON(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return value
	}
	return normalized
}

func TestSplitNativeThoughtAnswerParity(t *testing.T) {
	for _, row := range loadDecisionsFixture(t).Split {
		thought, answer := SplitNativeThoughtAnswer(row.Input)
		if thought != row.Thought || answer != row.Answer {
			t.Errorf("split %q: got (%q, %q), want (%q, %q)",
				row.Input, thought, answer, row.Thought, row.Answer)
		}
	}
}

func TestSelectVisibleThoughtParity(t *testing.T) {
	for _, row := range loadDecisionsFixture(t).Visible {
		got := SelectVisibleThought(row.Response, row.Reasoning)
		if got != row.Expected {
			t.Errorf("visible %q/%q: got %q, want %q", row.Response, row.Reasoning, got, row.Expected)
		}
	}
}

func TestInterpretNativeParity(t *testing.T) {
	for _, row := range loadDecisionsFixture(t).Native {
		if row.Exception != "" {
			continue
		}
		calls := make([]domain.ToolCall, 0, len(row.Input.ToolCalls))
		for _, call := range row.Input.ToolCalls {
			calls = append(calls, domain.ToolCall{Name: call.Name, Arguments: call.Arguments})
		}
		got := InterpretNative(InterpretNativeInput{
			ResponseText:  row.Input.ResponseText,
			ReasoningText: row.Input.ReasoningText,
			ToolCalls:     calls,
			Truncated:     row.Input.Truncated,
			Streamed:      row.Input.Streamed,
			ToolExists: func(name string) bool {
				return name == "file_read" || name == "shell_exec"
			},
		})
		gotMap := normalizeJSON(decisionToMap(got)).(map[string]any)
		wantMap := normalizeJSON(row.Expected).(map[string]any)
		if !reflect.DeepEqual(gotMap, wantMap) {
			t.Errorf("native %+v:\n got %#v\nwant %#v", row.Input, gotMap, wantMap)
		}
	}
}

func TestInterpretJSONParity(t *testing.T) {
	for _, row := range loadDecisionsFixture(t).JSON {
		got := InterpretJSON(row.Input, row.Truncated)
		gotMap := normalizeJSON(decisionToMap(got)).(map[string]any)
		wantMap := normalizeJSON(row.Expected).(map[string]any)
		if !reflect.DeepEqual(gotMap, wantMap) {
			t.Errorf("json %q truncated=%v:\n got %#v\nwant %#v",
				row.Input, row.Truncated, gotMap, wantMap)
		}
	}
}

func TestSelectStrategyParity(t *testing.T) {
	for _, row := range loadDecisionsFixture(t).Strategy {
		caps := DefaultCapabilities()
		caps.SupportsToolCalling = row.Tool
		caps.SupportsJSONMode = row.JSONMode
		caps.UnknownFeatures = map[string]struct{}{}
		for _, feature := range row.Unknown {
			caps.UnknownFeatures[feature] = struct{}{}
		}
		tracker := NewSessionCapabilityTracker()
		for _, feature := range row.Failed {
			tracker.MarkFailed(feature, 1)
		}
		got := SelectStrategy(tracker, caps)
		var name string
		switch got {
		case StrategyNativeTools:
			name = "NATIVE_TOOLS"
		case StrategyJSONMode:
			name = "JSON_MODE"
		case StrategyPromptJSON:
			name = "PROMPT_JSON"
		case StrategyPlainText:
			name = "PLAIN_TEXT"
		}
		if name != row.Expected {
			t.Errorf("strategy tool=%v json=%v unknown=%v failed=%v: got %s, want %s",
				row.Tool, row.JSONMode, row.Unknown, row.Failed, name, row.Expected)
		}
	}
}

func TestRetryGateParity(t *testing.T) {
	cases := []struct {
		retries, max int
		want         string
	}{
		{0, 2, "round"},
		{1, 2, "round"},
		{2, 2, "salvage"},
		{3, 2, "salvage"},
	}
	for _, row := range cases {
		if got := RetryGateDecision(row.retries, row.max, StrategyPromptJSON); got != row.want {
			t.Errorf("retry gate %d/%d: got %s, want %s", row.retries, row.max, got, row.want)
		}
	}
}

func TestJSONHelperParity(t *testing.T) {
	raw, err := os.ReadFile("../../../parity/fixtures/json_helpers.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var rows []struct {
		Input      string `json:"input"`
		Parse      any    `json:"parse"`
		Fix        any    `json:"fix"`
		Normalized string `json:"normalized"`
		Answer     string `json:"answer"`
		Parsed     any    `json:"parsed"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	for _, row := range rows {
		gotParse := normalizeJSON(jsonx.Parse(row.Input))
		wantParse := normalizeJSON(row.Parse)
		if !reflect.DeepEqual(gotParse, wantParse) {
			t.Errorf("robust_json_parse %q:\n got %#v\nwant %#v", row.Input, gotParse, wantParse)
		}
		var gotFix any
		if fixed, ok := jsonx.TryFix(row.Input); ok {
			gotFix = normalizeJSON(fixed)
		}
		if !reflect.DeepEqual(gotFix, normalizeJSON(row.Fix)) {
			t.Errorf("try_fix_json %q:\n got %#v\nwant %#v", row.Input, gotFix, row.Fix)
		}
		if got := jsonx.Normalize(row.Input); got != row.Normalized {
			t.Errorf("normalize %q: got %q, want %q", row.Input, got, row.Normalized)
		}
		if got := jsonx.ExtractAnswer(row.Input); got != row.Answer {
			t.Errorf("extract_answer %q: got %q, want %q", row.Input, got, row.Answer)
		}
		gotParsed := normalizeJSON(jsonx.ParseResponse(row.Input))
		wantParsed := normalizeJSON(row.Parsed)
		if !reflect.DeepEqual(gotParsed, wantParsed) {
			t.Errorf("parse_json_response %q:\n got %#v\nwant %#v", row.Input, gotParsed, wantParsed)
		}
	}
}
