package agents

import "testing"

func TestCallingStrategyStringValues(t *testing.T) {
	cases := []struct {
		strategy CallingStrategy
		want     string
	}{
		{StrategyNativeTools, "NATIVE_TOOLS"},
		{StrategyJSONMode, "JSON_MODE"},
		{StrategyPromptJSON, "PROMPT_JSON"},
		{StrategyPlainText, "PLAIN_TEXT"},
	}
	for _, tc := range cases {
		if got := tc.strategy.String(); got != tc.want {
			t.Errorf("%v.String() = %q, want %q", tc.strategy, got, tc.want)
		}
	}
}

func TestRetryGateStrategyAgnostic(t *testing.T) {
	cases := []struct {
		retries, max int
		strategy     CallingStrategy
		want         string
	}{
		{1, 2, StrategyJSONMode, "round"},
		{2, 2, StrategyJSONMode, "salvage"},
	}
	for _, tc := range cases {
		if got := RetryGateDecision(tc.retries, tc.max, tc.strategy); got != tc.want {
			t.Errorf("retry gate %d/%d %v = %q, want %q",
				tc.retries, tc.max, tc.strategy, got, tc.want)
		}
	}
}

func TestAgentStepDefaults(t *testing.T) {
	step := NewAgentStep(0)
	if step.StrategyUsed != StrategyNativeTools {
		t.Fatalf("default strategy = %v", step.StrategyUsed)
	}
	if step.ToolCalls == nil || step.ToolOutputs == nil {
		t.Fatal("step slices must be non-nil")
	}
	if explicit := NewAgentStep(StrategyJSONMode); explicit.StrategyUsed != StrategyJSONMode {
		t.Fatalf("explicit strategy = %v", explicit.StrategyUsed)
	}
}
