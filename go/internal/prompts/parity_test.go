package prompts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentnexus/internal/config"
)

func loadPromptFixture(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../../parity/fixtures/prompts.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return data
}

func normalizePrompt(t *testing.T, value any, root string) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := strings.ReplaceAll(string(raw), strings.ReplaceAll(root, `\`, `\\`), "<ROOT>")
	text = strings.ReplaceAll(text, root, "<ROOT>")
	var out any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestPreferencePromptScopeAndConsent(t *testing.T) {
	for _, thinking := range []bool{false, true} {
		rules := SystemRules(thinking)
		for _, part := range []string{"scope=workspace", "category=preference", "用户确认", "reply.language"} {
			if !strings.Contains(rules, part) {
				t.Errorf("rules thinking=%v missing %q", thinking, part)
			}
		}
	}
}

func TestPromptParity(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	os.Unsetenv("TERM_PROGRAM")
	fixture := loadPromptFixture(t)

	persona := config.PersonaConfig{
		AgentName: "Nexus",
		Identity:  "工程师",
		Tone:      "直接",
		Projects: []config.PersonaProject{
			{Name: "AgentNexus", Focus: "Go 重写"},
			{Name: "Other", Focus: "进行中"},
		},
	}
	expectedPersona := fixture["persona"].(map[string]any)["compiled"].(string)
	if got := CompilePersona(persona); got != expectedPersona {
		t.Fatalf("persona mismatch:\n got %q\nwant %q", got, expectedPersona)
	}
	if got := CoreFragments(); got != fixture["core_fragments"].(string) {
		t.Fatalf("core fragments mismatch")
	}

	root := t.TempDir()
	globalFile := filepath.Join(root, "global-AGENTS.md")
	writeFile(t, globalFile, "global rules")
	projectRoot := filepath.Join(root, "project")
	nested := filepath.Join(projectRoot, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(projectRoot, "AGENTS.md"), "root rules")
	writeFile(t, filepath.Join(projectRoot, "a", "AGENTS.md"), "a rules")
	writeFile(t, filepath.Join(nested, "AGENTS.md"), "b rules")
	longDir := filepath.Join(root, "long")
	if err := os.MkdirAll(longDir, 0o755); err != nil {
		t.Fatalf("mkdir long: %v", err)
	}
	writeFile(t, filepath.Join(longDir, "AGENTS.md"), strings.Repeat("x", 9000))

	now := time.Date(2026, 12, 7, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))
	environment := normalizeEnvironment(EnvironmentBlock(nested, now), root)
	wantEnvironment := normalizeEnvironment(strings.ReplaceAll(fixture["environment"].(string), "<ROOT>", root), root)
	if environment != wantEnvironment {
		t.Fatalf("environment mismatch:\n got %q\nwant %q", environment, wantEnvironment)
	}
	projectInstructions := normalizePromptString(ProjectInstructions(nested, globalFile), root)
	if projectInstructions != fixture["project_instructions"].(string) {
		t.Fatalf("project instructions mismatch:\n got %s\nwant %s", projectInstructions, fixture["project_instructions"])
	}
	longInstructions := normalizePromptString(ProjectInstructions(longDir, filepath.Join(root, "missing.md")), root)
	if longInstructions != fixture["long_instructions"].(string) {
		t.Fatalf("long instructions mismatch")
	}

	sections := BuildSections(Sections{
		Memory:       "== 记忆 ==\nremember this",
		Conversation: "== 近期对话 ==\nuser: hi",
		Skills:       "== 技能 ==\nskill-a",
		MCP:          "== MCP ==\nmcp-a",
		Project:      "== 项目指令 ==\nfake",
		Appendix:     "be terse",
		Environment:  "== 运行环境 ==\nfake",
		Todo:         "== 待办 ==\n- [ ] task",
	})
	gotSections := normalizePrompt(t, sections, root)
	wantSections := normalizePrompt(t, fixture["sections_full"], root)
	if !jsonEqual(t, gotSections, wantSections) {
		t.Fatalf("sections mismatch")
	}

	toolsDesc := "- file_read: read [low]\n- shell_exec: run [high]"
	messages := AssembleMessages("SYSTEM RULES", toolsDesc, sections, "what is this?", "== workflow ==\nstep 1", true)
	gotMessages := normalizePrompt(t, messages, root)
	wantMessages := normalizePrompt(t, fixture["messages_full"], root)
	if !jsonEqual(t, gotMessages, wantMessages) {
		gotRaw, _ := json.MarshalIndent(gotMessages, "", "  ")
		wantRaw, _ := json.MarshalIndent(wantMessages, "", "  ")
		t.Fatalf("messages mismatch:\n got %s\nwant %s", gotRaw, wantRaw)
	}

	native := AssembleMessages("SYSTEM RULES", toolsDesc, sections, "q", "", false)
	if !jsonEqual(t, normalizePrompt(t, native, root), normalizePrompt(t, fixture["messages_native"], root)) {
		t.Fatalf("native messages mismatch")
	}
	empty := AssembleMessages("SYSTEM RULES", "", map[string]string{}, "hello", "", true)
	if !jsonEqual(t, normalizePrompt(t, empty, root), normalizePrompt(t, fixture["messages_empty"], root)) {
		t.Fatalf("empty messages mismatch")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func normalizeEnvironment(value, root string) string {
	value = strings.ReplaceAll(value, root, "<ROOT>")
	value = strings.ReplaceAll(value, `\`, "/")
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		if strings.HasPrefix(line, "操作系统: ") {
			lines[index] = "操作系统: <OS>"
		}
	}
	return strings.Join(lines, "\n")
}

func normalizePromptString(value, root string) string {
	value = strings.ReplaceAll(value, filepath.ToSlash(root), "<ROOT>")
	return strings.ReplaceAll(value, root, "<ROOT>")
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}
