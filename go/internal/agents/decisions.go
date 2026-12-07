package agents

import (
	"regexp"
	"strings"

	"agentnexus/internal/domain"
	"agentnexus/internal/jsonx"
)

const wsChars = `[\t\n\v\f\r \x{001c}-\x{001f}\x{0085}\x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
const wsCharStar = wsChars + "*"

var (
	thoughtMarkerRe = regexp.MustCompile(`(?i)^` + wsCharStar + `[*_]{0,2}` + wsCharStar + `(?:thought|thinking|分析思考|思考过程|思考|想法|分析)` + wsCharStar + `[*_]{0,2}` + wsCharStar + `[:：]` + wsCharStar)
	finalAnswerRe   = regexp.MustCompile(`(?i)[*_]{0,2}` + wsCharStar + `(?:最终答案|final` + wsCharStar + `answer)` + wsCharStar + `[*_]{0,2}` + wsCharStar + `[:：]` + wsCharStar)
	sentenceEndRe   = regexp.MustCompile(`[。！？!?]`)
)

func SplitNativeThoughtAnswer(text string) (string, string) {
	t := strings.TrimSpace(text)
	if t == "" {
		return "", ""
	}
	marker := thoughtMarkerRe.FindStringIndex(t)
	if marker == nil {
		return "", t
	}
	body := t[marker[1]:]
	if answer := finalAnswerRe.FindStringIndex(body); answer != nil {
		return strings.TrimSpace(body[:answer[0]]), strings.TrimSpace(body[answer[1]:])
	}
	if sentence := sentenceEndRe.FindStringIndex(body); sentence != nil {
		head := strings.TrimSpace(body[:sentence[1]])
		rest := strings.TrimSpace(body[sentence[1]:])
		if rest != "" {
			return head, rest
		}
	}
	return body, ""
}

type InterpretNativeInput struct {
	ResponseText  string
	ReasoningText string
	ToolCalls     []domain.ToolCall
	Truncated     bool
	Streamed      bool
	ToolExists    func(string) bool
}

func InterpretNative(input InterpretNativeInput) ModelDecision {
	calls := input.ToolCalls

	if input.Truncated {
		if len(calls) > 0 {
			return ModelDecision{
				Kind:             "fault",
				Reason:           RetryTruncated,
				Detail:           "finish_reason=length",
				FailPendingCalls: true,
			}
		}
		return ModelDecision{Kind: "fault", Reason: RetryTruncated, Detail: "finish_reason=length"}
	}

	if len(calls) > 0 {
		return ModelDecision{
			Kind:      "tools",
			ToolCalls: append([]domain.ToolCall(nil), calls...),
			Thought:   SelectVisibleThought(input.ResponseText, input.ReasoningText),
			Text:      strings.TrimSpace(input.ResponseText),
		}
	}

	text := input.ResponseText
	if text == "" {
		text = input.ReasoningText
	}
	if text == "" {
		return ModelDecision{Kind: "fault", NoToolsNoText: true}
	}

	if recovered, ok := recoverProtocolJSON(input.ResponseText, input.ToolExists); ok {
		return recovered
	}

	reasoning := strings.TrimSpace(input.ReasoningText)
	response := strings.TrimSpace(input.ResponseText)

	decision := ModelDecision{Kind: "answer"}
	if input.Streamed {
		decision.PersistReasoning = reasoning
	} else if reasoning != "" && response != "" {
		decision.DisplayThought = reasoning
	} else {
		thought, answer := SplitNativeThoughtAnswer(text)
		if thought != "" && answer != "" {
			decision.DisplayThought = thought
		}
	}

	if reasoning != "" && !input.Streamed && response != "" {
		decision.Text = response
	} else {
		_, answer := SplitNativeThoughtAnswer(text)
		stripped := strings.TrimSpace(thoughtMarkerRe.ReplaceAllString(text, ""))
		if answer != "" {
			decision.Text = answer
		} else if stripped != "" {
			decision.Text = stripped
		} else {
			decision.Text = text
		}
	}
	return decision
}

func recoverProtocolJSON(responseText string, toolExists func(string) bool) (ModelDecision, bool) {
	text := jsonx.Normalize(responseText)
	if text == "" || !strings.Contains(text, "{") {
		return ModelDecision{}, false
	}
	parsed := jsonx.Parse(responseText)
	ptype, _ := parsed["type"].(string)
	if ptype == "tool_call" {
		tool, _ := parsed["tool"].(string)
		if toolExists != nil && toolExists(tool) {
			params, _ := parsed["params"].(map[string]any)
			return ModelDecision{
				Kind:                  "tools",
				ToolCalls:             []domain.ToolCall{{Name: tool, Arguments: params}},
				Thought:               "",
				RecoveredProtocolJSON: true,
			}, true
		}
	}
	if ptype == "answer" && strings.Contains(text, `"answer"`) {
		answer, _ := parsed["text"].(string)
		return ModelDecision{Kind: "answer", Text: answer, RecoveredProtocolJSON: true}, true
	}
	return ModelDecision{}, false
}

func SelectVisibleThought(responseText, reasoningText string) string {
	reasoning := strings.TrimSpace(reasoningText)
	if reasoning != "" {
		return reasoning
	}
	text := strings.TrimSpace(responseText)
	if text == "" {
		return ""
	}
	if parsed, ok := jsonx.TryFix(text); ok {
		if object, isObject := parsed.(map[string]any); isObject {
			rawThought, hasThought := object["thought"]
			thought := ""
			if hasThought {
				thought = strings.TrimSpace(jsonx.PyString(rawThought))
			}
			if thought != "" {
				return thought
			}
			if _, exists := object["tool"]; exists {
				return ""
			}
			if _, exists := object["answer"]; exists {
				return ""
			}
			if _, exists := object["params"]; exists {
				return ""
			}
		}
	}
	if marker := thoughtMarkerRe.FindStringIndex(text); marker != nil {
		body := text[marker[1]:]
		if answer := finalAnswerRe.FindStringIndex(body); answer != nil {
			return strings.TrimSpace(body[:answer[0]])
		}
		return body
	}
	return text
}

func InterpretJSON(responseText string, truncated bool) ModelDecision {
	if responseText == "" {
		return ModelDecision{Kind: "fault", Reason: RetryEmptyResponse}
	}
	if truncated {
		return ModelDecision{Kind: "fault", Reason: RetryTruncated, Detail: "finish_reason=length"}
	}
	parsed := jsonx.Parse(responseText)
	ptype, _ := parsed["type"].(string)
	if ptype == "error" {
		return ModelDecision{Kind: "fault", Reason: RetryParseError, Detail: jsonx.PyString(parsed["reason"])}
	}
	if ptype == "tool_call" {
		tool, _ := parsed["tool"].(string)
		params, _ := parsed["params"].(map[string]any)
		thought := ""
		if raw, exists := parsed["thought"]; exists {
			thought = jsonx.PyString(raw)
		}
		return ModelDecision{
			Kind:      "tools",
			ToolCalls: []domain.ToolCall{{Name: tool, Arguments: params}},
			Thought:   thought,
		}
	}
	if ptype == "answer" {
		answer, _ := parsed["text"].(string)
		return ModelDecision{Kind: "answer", Text: answer}
	}
	return ModelDecision{Kind: "fault", Reason: RetryClassifyError, Detail: jsonx.PyString(parsed["reason"])}
}

func RetryGateDecision(jsonRetries, maxJSONRetries int, strategy CallingStrategy) string {
	if jsonRetries < maxJSONRetries {
		return "round"
	}
	return "salvage"
}
