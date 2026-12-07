package prompts

import (
	"embed"
	"path"
	"strings"
)

//go:embed assets/eval_*.txt
var evalPromptFS embed.FS

func LoadEvalPrompt(name string) string {
	raw, err := evalPromptFS.ReadFile(path.Join("assets", name+".txt"))
	if err != nil {
		return ""
	}
	return normalizeAsset(string(raw))
}

func EvalPromptNames() []string {
	entries, err := evalPromptFS.ReadDir("assets")
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "eval_") && strings.HasSuffix(name, ".txt") {
			out = append(out, strings.TrimSuffix(name, ".txt"))
		}
	}
	return out
}
