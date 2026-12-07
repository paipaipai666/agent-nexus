package jsonx

import "testing"

func TestParseCallingStrategyCases(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantType string
		wantText string
		wantTool string
	}{
		{
			name:     "standard answer",
			input:    `{"answer": "hello"}`,
			wantType: "answer",
			wantText: "hello",
		},
		{
			name:     "markdown fence without language",
			input:    "```\n{\"answer\": \"world\"}\n```",
			wantType: "answer",
			wantText: "world",
		},
		{
			name:     "trailing comma in tool call",
			input:    `{"tool": "search", "params": {"q": "test",},}`,
			wantType: "tool_call",
			wantTool: "search",
		},
		{
			name:     "extra text after object",
			input:    `{"answer": "done"} More text here...`,
			wantType: "answer",
			wantText: "done",
		},
		{
			name:     "markdown fence with surrounding prose",
			input:    "Some preamble\n```json\n{\"answer\": \"yes\"}\n```\nSome postamble",
			wantType: "answer",
			wantText: "yes",
		},
		{
			name:     "full width colon",
			input:    `{"answer"： "hello"}`,
			wantType: "answer",
			wantText: "hello",
		},
		{
			name:     "full width punctuation tool call",
			input:    `{"tool"： "web_search"， "params"： {"query"： "test"}}`,
			wantType: "tool_call",
			wantTool: "web_search",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Parse(tc.input)
			if got["type"] != tc.wantType {
				t.Fatalf("Parse(%q).type = %v, want %q", tc.input, got["type"], tc.wantType)
			}
			if tc.wantText != "" && got["text"] != tc.wantText {
				t.Fatalf("Parse(%q).text = %v, want %q", tc.input, got["text"], tc.wantText)
			}
			if tc.wantTool != "" && got["tool"] != tc.wantTool {
				t.Fatalf("Parse(%q).tool = %v, want %q", tc.input, got["tool"], tc.wantTool)
			}
		})
	}
}

func TestClassifyParsed(t *testing.T) {
	cases := []struct {
		name     string
		input    map[string]any
		wantType string
		wantText string
		wantTool string
	}{
		{
			name:     "tool call",
			input:    map[string]any{"tool": "search", "params": map[string]any{"q": "x"}},
			wantType: "tool_call",
			wantTool: "search",
		},
		{
			name:     "answer",
			input:    map[string]any{"answer": "42"},
			wantType: "answer",
			wantText: "42",
		},
		{
			name:     "single key fallback",
			input:    map[string]any{"summary": "ok"},
			wantType: "answer",
			wantText: "ok",
		},
		{
			name:     "unknown object",
			input:    map[string]any{"foo": 1, "bar": 2},
			wantType: "error",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.input)
			if got["type"] != tc.wantType {
				t.Fatalf("Classify(%v).type = %v, want %q", tc.input, got["type"], tc.wantType)
			}
			if tc.wantText != "" && got["text"] != tc.wantText {
				t.Fatalf("Classify(%v).text = %v, want %q", tc.input, got["text"], tc.wantText)
			}
			if tc.wantTool != "" && got["tool"] != tc.wantTool {
				t.Fatalf("Classify(%v).tool = %v, want %q", tc.input, got["tool"], tc.wantTool)
			}
		})
	}
}
