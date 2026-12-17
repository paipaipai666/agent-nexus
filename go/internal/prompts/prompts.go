package prompts

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentnexus/internal/config"
)

//go:embed assets/react.txt
var reactTemplate string

//go:embed assets/react_think.txt
var reactThinkTemplate string

//go:embed assets/stance.txt
var stanceFragment string

//go:embed assets/autonomy.txt
var autonomyFragment string

//go:embed assets/accountability.txt
var accountabilityFragment string

const priorityPreamble = "== 准则优先级 ==\n" +
	"当以下原则之间存在冲突时，按此顺序裁决：\n" +
	"1. 安全约束 > 用户操作边界 > 核心准则 > 问责机制\n" +
	"2. 高风险操作的安全约束永远不可被其他原则覆盖\n" +
	"3. '直接指出问题'不等于'绕过安全确认直接执行'\n" +
	"4. 如果两条原则冲突且无法调和，选择更保守的行动并说明理由"

func normalizeAsset(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func SystemRules(thinking bool) string {
	if thinking {
		return strings.TrimRight(normalizeAsset(reactThinkTemplate), "\n")
	}
	return strings.TrimRight(normalizeAsset(reactTemplate), "\n")
}

func CoreFragments() string {
	parts := []string{priorityPreamble,
		strings.TrimSpace(normalizeAsset(stanceFragment)),
		strings.TrimSpace(normalizeAsset(autonomyFragment)),
		strings.TrimSpace(normalizeAsset(accountabilityFragment)),
	}
	out := []string{}
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, "\n\n")
}

func CompilePersona(persona config.PersonaConfig) string {
	lines := []string{}
	if persona.AgentName != "" {
		lines = append(lines, fmt.Sprintf("你的名字是 %s。在回答中保持这个身份的一致性。", persona.AgentName))
	}
	if persona.Identity != "" {
		lines = append(lines, fmt.Sprintf("你的角色：%s。以这个角色的专业视角分析问题、给出建议。", persona.Identity))
	}
	if persona.Tone != "" {
		lines = append(lines, fmt.Sprintf("沟通风格：%s。在所有回复中贯彻这一风格，包括错误说明和不确定性表达。", persona.Tone))
	}
	if len(persona.Projects) > 0 {
		lines = append(lines, "当前关注：")
		for _, project := range persona.Projects {
			lines = append(lines, fmt.Sprintf("- %s：%s", project.Name, project.Focus))
		}
		lines = append(lines, "当用户的问题涉及以上领域时，优先利用这些上下文。")
	}
	if len(lines) == 0 {
		return ""
	}
	return "== Persona ==\n" + strings.Join(lines, "\n")
}

func JSONFormatSection() string {
	return "== 输出格式（严格遵守）==\n" +
		"你必须在每次回复中输出合法的 JSON 对象。\n\n" +
		"调用工具时:\n" +
		`{"thought": "1-3句简洁分析，说明意图和依据", "tool": "工具名", "params": {"参数名": "值", ...}}` + "\n\n" +
		"给出最终答案时:\n" +
		`{"answer": "你的完整回答"}` + "\n\n" +
		`答案中的换行用 \n 表示，双引号用 \" 转义。`
}

func EnvironmentBlock(cwd string, now time.Time) string {
	if cwd == "" {
		workingDir, err := os.Getwd()
		if err == nil {
			cwd = workingDir
		}
	}
	terminal := os.Getenv("TERM_PROGRAM")
	if terminal == "" {
		terminal = os.Getenv("TERM")
	}
	if terminal == "" {
		terminal = "unknown"
	}
	stamp := now.Format("2006-01-02 15:04")
	rawOffset := now.Format("-0700")
	offset := fmt.Sprintf(" (UTC%s:%s)", rawOffset[:3], rawOffset[3:])
	return "== 运行环境 ==\n" +
		fmt.Sprintf("操作系统: %s %s\n", osName(), osRelease()) +
		fmt.Sprintf("工作目录: %s\n", cwd) +
		fmt.Sprintf("终端: %s\n", terminal) +
		fmt.Sprintf("当前时间: %s%s", stamp, offset)
}

const maxAgentsFileChars = 8000
const maxAgentsTotalChars = 20000

func ProjectInstructions(cwd, globalPath string) string {
	anchor := cwd
	if anchor == "" {
		workingDir, err := os.Getwd()
		if err == nil {
			anchor = workingDir
		}
	}
	anchor, _ = filepath.Abs(anchor)
	if globalPath == "" {
		if home, err := config.HomeDir(); err == nil {
			globalPath = filepath.Join(home, "AGENTS.md")
		}
	}
	candidates := []string{}
	if globalPath != "" {
		if info, err := os.Stat(globalPath); err == nil && !info.IsDir() {
			candidates = append(candidates, globalPath)
		}
	}
	chainDirs := []string{anchor}
	for parent := filepath.Dir(anchor); parent != anchor; parent = filepath.Dir(parent) {
		chainDirs = append(chainDirs, parent)
		anchor = parent
	}
	for index := len(chainDirs) - 1; index >= 0; index-- {
		candidate := filepath.Join(chainDirs[index], "AGENTS.md")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			candidates = append(candidates, candidate)
		}
	}
	seen := map[string]struct{}{}
	type entry struct {
		path string
		text string
	}
	chain := []entry{}
	for _, candidate := range candidates {
		resolved, err := filepath.Abs(candidate)
		if err != nil {
			resolved = candidate
		}
		key := strings.ToLower(resolved)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		raw, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(raw))
		if text != "" {
			chain = append(chain, entry{path: candidate, text: text})
		}
	}
	if len(chain) == 0 {
		return ""
	}
	header := "== 项目指令（AGENTS.md）==\n" +
		"以下指令来自用户全局配置与工作目录层级中的 AGENTS.md，按优先级从低到高排列。\n" +
		"若指令相互冲突，以路径更接近工作目录的文件为准；安全约束永远优先于项目指令。"
	sections := []string{}
	for _, item := range chain {
		text := item.text
		if len([]rune(text)) > maxAgentsFileChars {
			text = string([]rune(text)[:maxAgentsFileChars]) + "\n…（本文件已截断）"
		}
		sections = append(sections, fmt.Sprintf("<project_instructions path=\"%s\">\n%s\n</project_instructions>",
			filepath.ToSlash(item.path), text))
	}
	total := len([]rune(header))
	kept := []string{}
	for index := len(sections) - 1; index >= 0; index-- {
		section := sections[index]
		length := len([]rune(section))
		if total+length+2 <= maxAgentsTotalChars {
			kept = append([]string{section}, kept...)
			total += length + 2
		}
	}
	dropped := len(sections) - len(kept)
	parts := []string{header}
	parts = append(parts, kept...)
	if dropped > 0 {
		parts = append(parts, fmt.Sprintf("…（%d 个更低优先级的 AGENTS.md 因总量预算被省略）", dropped))
	}
	return strings.Join(parts, "\n\n")
}

type Sections struct {
	Private          string
	Memory           string
	Conversation     string
	Skills           string
	MCP              string
	ProfileFragments string
	ProfileGuidance  string
	Project          string
	Appendix         string
	Environment      string
	Todo             string
}

func BuildSections(sections Sections) map[string]string {
	out := map[string]string{}
	add := func(key, value string) {
		if value != "" {
			out[key] = value
		}
	}
	add("private", sections.Private)
	add("memory", sections.Memory)
	add("conversation", sections.Conversation)
	add("skills", sections.Skills)
	add("mcp", sections.MCP)
	add("profile_fragments", sections.ProfileFragments)
	add("profile_guidance", sections.ProfileGuidance)
	add("project_instructions", sections.Project)
	add("append_system_prompt", sections.Appendix)
	add("environment", sections.Environment)
	add("todo", sections.Todo)
	return out
}

var staticSections = []string{"skills", "mcp", "profile_fragments", "profile_guidance", "project_instructions", "append_system_prompt"}
var volatileSections = []string{"environment", "todo"}

func AssembleMessages(systemRules, toolsDesc string, sections map[string]string, question, workflowContext string, includeToolsDesc bool) []map[string]any {
	messages := []map[string]any{{"role": "system", "content": systemRules}}
	if sections["private"] != "" {
		messages = append(messages, map[string]any{"role": "system", "content": sections["private"], "private": true})
	}
	if sections["memory"] != "" {
		messages = append(messages, map[string]any{"role": "system", "content": sections["memory"]})
	}
	if sections["conversation"] != "" {
		messages = append(messages, map[string]any{"role": "system", "content": sections["conversation"]})
	}
	if staticText := joinGroup(sections, staticSections); staticText != "" {
		messages = append(messages, map[string]any{"role": "system", "content": staticText})
	}
	if includeToolsDesc && toolsDesc != "" {
		messages = append(messages, map[string]any{"role": "system", "content": "== 可用工具 ==\n" + toolsDesc})
	}
	if volatileText := joinGroup(sections, volatileSections); volatileText != "" {
		messages = append(messages, map[string]any{"role": "system", "content": volatileText})
	}
	if workflowContext != "" {
		messages = append(messages, map[string]any{"role": "system", "content": workflowContext})
	}
	messages = append(messages, map[string]any{"role": "user", "content": "== 当前任务 ==\nQuestion: " + question})
	return messages
}

func joinGroup(sections map[string]string, names []string) string {
	parts := []string{}
	for _, name := range names {
		if sections[name] != "" {
			parts = append(parts, sections[name])
		}
	}
	return strings.Join(parts, "\n\n")
}
