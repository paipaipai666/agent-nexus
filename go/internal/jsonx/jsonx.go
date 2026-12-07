package jsonx

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const pySpaceClass = `[\t\n\v\f\r \x{001c}-\x{001f}\x{0085}\x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`

var (
	markdownFenceRe = regexp.MustCompile(`(?s)` + "```" + `(?:json)?` + pySpaceClass + `*\n?(.*?)\n?` + "```")
	trailingCommaRe = regexp.MustCompile(`,` + pySpaceClass + `*([}\]])`)
	answerFieldRe   = regexp.MustCompile(`"answer"` + pySpaceClass + `*:` + pySpaceClass + `*"((?:\\.|[^"\\])*)"` + pySpaceClass + `*(?:,|})`)
)

var jsonishTranslation = map[rune]rune{
	'：': ':',
	'，': ',',
	'｛': '{',
	'｝': '}',
	'［': '[',
	'］': ']',
	'（': '(',
	'）': ')',
	'“': '"',
	'”': '"',
	'‘': '\'',
	'’': '\'',
}

func Normalize(text string) string {
	if text == "" {
		return text
	}
	return strings.Map(func(r rune) rune {
		if mapped, ok := jsonishTranslation[r]; ok {
			return mapped
		}
		return r
	}, text)
}

func Parse(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{"type": "error", "reason": "empty response"}
	}
	clean := strings.TrimSpace(raw)
	if data, ok := decode(clean); ok {
		return Classify(data)
	}
	if match := markdownFenceRe.FindStringSubmatch(clean); match != nil {
		clean = strings.TrimSpace(match[1])
	}
	if data, ok := decode(trailingCommaRe.ReplaceAllString(clean, "$1")); ok {
		return Classify(data)
	}
	normalized := Normalize(clean)
	if normalized != clean {
		if data, ok := decode(normalized); ok {
			return Classify(data)
		}
	}
	if data, ok := TryFix(normalized); ok && Truthy(data) {
		return Classify(data)
	}
	fixed := fixStringInternals(normalized)
	if fixed != normalized {
		if data, ok := decode(fixed); ok {
			return Classify(data)
		}
	}
	if data, ok := TryFix(fixed); ok && Truthy(data) {
		return Classify(data)
	}
	return map[string]any{
		"type":   "error",
		"reason": "JSON parse failed after all repair attempts",
		"raw":    truncateRunes(raw, 500),
	}
}

func Classify(data any) map[string]any {
	object, ok := data.(map[string]any)
	if !ok {
		return map[string]any{"type": "error", "reason": "JSON is not an object"}
	}
	if tool, existsTool := object["tool"]; existsTool {
		if params, existsParams := object["params"]; existsParams {
			paramMap, ok := params.(map[string]any)
			if !ok {
				paramMap = map[string]any{}
			}
			return map[string]any{"type": "tool_call", "tool": PyString(tool), "params": paramMap}
		}
	}
	if answer, ok := object["answer"]; ok {
		return map[string]any{"type": "answer", "text": PyString(answer)}
	}
	if len(object) == 1 {
		for _, value := range object {
			return map[string]any{"type": "answer", "text": PyString(value)}
		}
	}
	return map[string]any{"type": "error", "reason": "JSON missing 'tool' or 'answer' key"}
}

func TryFix(text string) (any, bool) {
	if text == "" {
		return nil, false
	}
	s := Normalize(strings.TrimSpace(text))
	start := strings.Index(s, "{")
	if start == -1 {
		return nil, false
	}
	depth := 0
	end := -1
	for index, ch := range s {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				end = index
				break
			}
		}
	}
	if end == -1 {
		s += "}"
		end = len(s) - 1
	}
	candidate := s[start : end+1]
	candidate = trailingCommaRe.ReplaceAllString(candidate, "$1")
	data, ok := decode(candidate)
	if !ok {
		return nil, false
	}
	if !stringsClosed(candidate) {
		return nil, false
	}
	return data, true
}

func stringsClosed(text string) bool {
	i := 0
	runes := []rune(text)
	for i < len(runes) {
		if runes[i] == '\\' {
			i += 2
			continue
		}
		if runes[i] == '"' {
			i++
			for i < len(runes) {
				if runes[i] == '\\' {
					i += 2
					continue
				}
				if runes[i] == '"' {
					break
				}
				i++
			}
			if i >= len(runes) {
				return false
			}
		}
		i++
	}
	return true
}

func fixStringInternals(text string) string {
	var result strings.Builder
	result.Grow(len(text))
	inString := false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if !inString {
			result.WriteRune(ch)
			if ch == '"' {
				inString = true
			}
			continue
		}
		if ch == '\\' && i+1 < len(runes) {
			result.WriteRune(ch)
			result.WriteRune(runes[i+1])
			i++
			continue
		}
		switch ch {
		case '"':
			result.WriteRune(ch)
			inString = false
		case '\n':
			result.WriteString(`\n`)
		case '\r':
			result.WriteString(`\r`)
		case '\t':
			result.WriteString(`\t`)
		default:
			result.WriteRune(ch)
		}
	}
	return result.String()
}

func ExtractAnswer(text string) string {
	if text == "" {
		return ""
	}
	normalized := Normalize(strings.TrimSpace(text))
	if parsed, ok := TryFix(normalized); ok {
		if object, isObject := parsed.(map[string]any); isObject {
			if answer, exists := object["answer"]; exists {
				return PyString(answer)
			}
			if len(object) == 1 {
				for _, value := range object {
					return PyString(value)
				}
			}
		}
	}
	if match := answerFieldRe.FindStringSubmatch(normalized); match != nil {
		quoted := `"` + match[1] + `"`
		var decoded string
		if err := json.Unmarshal([]byte(quoted), &decoded); err == nil {
			return decoded
		}
		return strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\"`, `"`).Replace(match[1])
	}
	return strings.TrimSpace(text)
}

func ParseResponse(text string) map[string]any {
	if strings.TrimSpace(text) == "" {
		return map[string]any{"type": "error", "reason": "empty response"}
	}
	if data, ok := TryFix(text); ok && Truthy(data) {
		return Classify(data)
	}
	trimmed := strings.TrimSpace(text)
	fixed := fixStringInternals(trimmed)
	if fixed != trimmed {
		if data, ok := TryFix(fixed); ok && Truthy(data) {
			return Classify(data)
		}
	}
	return map[string]any{"type": "error", "reason": "not valid JSON"}
}

func PyString(value any) string {
	switch v := value.(type) {
	case nil:
		return "None"
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		if v == float64(int64(v)) && v < 1e16 && v > -1e16 {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'g', -1, 64)
	case json.Number:
		return v.String()
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, reprPyString(key)+": "+pyRepr(v[key]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, pyRepr(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return fmt.Sprint(value)
	}
}

func pyRepr(value any) string {
	if text, ok := value.(string); ok {
		return reprPyString(text)
	}
	return PyString(value)
}

func reprPyString(value string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(value)
	return "'" + escaped + "'"
}

func Truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case json.Number:
		parsed, err := v.Float64()
		return err != nil || parsed != 0
	case map[string]any:
		return len(v) > 0
	case []any:
		return len(v) > 0
	default:
		return true
	}
}

func decode(text string) (any, bool) {
	var data any
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		return nil, false
	}
	return data, true
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
