package memory

import (
	"encoding/json"
	"regexp"
	"strings"
)

var jsonFencePrefix = regexp.MustCompile(`(?m)^` + "```" + `(?:json)?\s*`)
var jsonFenceSuffix = regexp.MustCompile("\\n?```\\s*$")

func ParseMemoryPayload(response string) map[string]any {
	return parseMemoryPayload(response)
}

func parseMemoryPayload(response string) map[string]any {
	text := strings.TrimSpace(response)
	text = jsonFencePrefix.ReplaceAllString(text, "")
	text = jsonFenceSuffix.ReplaceAllString(text, "")
	var data map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &data); err != nil {
		return map[string]any{}
	}
	return data
}
