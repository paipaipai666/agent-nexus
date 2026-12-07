> **[中文](Prompt-System.md) | [English](Prompt-System.en.md)**

# 📝 提示词系统

提示词以 `go:embed` 从各包自己的 `assets/` 目录嵌入，不使用 Jinja2，也不依赖运行时文件路径：

| 包 | 目录 | 内容 |
|------|------|------|
| `go/internal/prompts` | `assets/` | `react.txt`、`react_think.txt`、`stance.txt`、`autonomy.txt`、`accountability.txt`、`eval_*.txt` |
| `go/internal/memory` | `assets/` | `memory_extract.txt`、`memory_gate.txt`、`memory_segment_summarize.txt` |
| `go/internal/rag` | `assets/` | `rag_query_rewrite.txt`、`rag_multi_query.txt`、`rag_hyde.txt` |

变量注入使用 `fmt.Sprintf` 或 `strings.ReplaceAll`（如 `{query}`、`{rewritten_query}`、`{count}`），没有模板引擎。

## 模板分类

| 类别 | 文件 | 用途 |
|------|------|------|
| **Agent** | `react.txt`, `react_think.txt` | ReAct 系统提示词（普通 / 思考模式） |
| **记忆** | `memory_extract.txt`, `memory_gate.txt`, `memory_segment_summarize.txt` | 记忆提取、写入门控、分段压缩 |
| **RAG 增强** | `rag_query_rewrite.txt`, `rag_multi_query.txt`, `rag_hyde.txt` | 检索前查询改写、多查询、HyDE |
| **评估** | `eval_answer_relevancy.txt`, `eval_citation.txt`, `eval_correctness.txt`, `eval_faithfulness.txt`, `eval_generate.txt`, `eval_precision.txt`, `eval_quality_batch.txt`, `eval_recall.txt`, `eval_refusal.txt`, `eval_relevancy.txt` | RAG 与质量评估指标 |
| **行为原则** | `assets/stance.txt`, `assets/autonomy.txt`, `assets/accountability.txt` | 平台级行为准则，无条件加载 |

当前仓库没有内置 `security.txt` 模板；安全约束由系统提示词中的规则与运行期工具治理共同提供。

## 行为原则 Fragment

`prompts.CoreFragments()` 每次构建提示词时**无条件加载**以下内容，不受 Skill Profile 影响：

| Fragment | 作用 | 核心规则 |
| --- | --- | --- |
| 优先级前言 | 冲突裁决顺序 | 安全约束 > 用户操作边界 > 核心准则 > 问责机制 |
| `stance.txt` | 立场总纲 | 不无脑同意，反对必须带证据 |
| `autonomy.txt` | 自主权边界 | 低/中/高风险三级分类，高风险操作需确认 |
| `accountability.txt` | 问责闭环 | 用户跳过建议时主动提醒 |

注入顺序：优先级前言 → `stance` → `autonomy` → `accountability`。这些文本与 Persona 一起追加到 `conversation` section 的末尾。

详见 [Persona 系统](Persona.md)。

## Persona Fragment

用户可在 `config.yaml` 的 `persona` 区块定义 Agent 的身份、语气和任务地图。运行时 `prompts.CompilePersona(config.PersonaConfig)` 将其编译为 prompt fragment。

```yaml
persona:
  agent_name: "Nexus"
  identity: "开发搭档"
  tone: "直接、简洁"
  projects:
    - name: "AgentNexus"
      focus: "v0.2.0 发布"
```

## 运行环境块

`prompts.EnvironmentBlock(cwd, now)` 渲染 `== 运行环境 ==`：操作系统与版本、工作目录（会话级 workspace）、终端（`TERM_PROGRAM`/`TERM`）、本地当前时间（精确到分钟，带 UTC 偏移）。不读取 CLAUDE.md。

## 项目指令（AGENTS.md 层级发现）

Codex 语义的 AGENTS.md 发现，按优先级从低到高：

1. `~/.agentnexus/AGENTS.md`（用户全局，可用 `AGENTNEXUS_HOME` 覆盖目录）
2. 从文件系统根到当前工作目录，每层目录的 `AGENTS.md`

更深的文件在冲突时覆盖更浅的文件；块内显式声明该优先级，且安全约束永远优先。单文件上限 8000 字符、总量上限 20000 字符，超预算时保留高优先级文件。实现位于 `prompts.ProjectInstructions(cwd, globalPath)`。

## 用户追加指令

`config.yaml` 的 `append_system_prompt`（多行文本）原样注入 `append_system_prompt` section，位于静态 section 组内、工具清单与环境块之前——高于平台默认行为准则，但不覆盖安全约束。

## 工具描述策略

- **Native 策略**：只下发 native function-calling schema，不发送文本工具清单。
- **JSON_MODE / PROMPT_JSON 策略**：无 native schema，`Registry.AvailableDescription` 生成的 `== 可用工具 ==` 文本清单作为唯一工具面。
- 策略降级到 JSON 类策略时，`Agent.degradeAndContinue` 重建初始消息块，补回文本清单。

## Section 组装

上下文由 `prompts.BuildSections` 生成命名 section，再由 `prompts.AssembleMessages` 按**稳定→易变**顺序组装：

| 顺序 | 消息组 | Section 键 | 易变性 |
| --- | --- | --- | --- |
| 0 | 系统规则 | `react.txt` / `react_think.txt` | 几乎不变 |
| 1 | 记忆 | `memory` | 压缩时变 |
| 2 | 对话 | `conversation`（含 Persona 与行为 fragments） | 压缩时变 |
| 3 | 静态 | `skills`、`mcp`、`profile_fragments`、`profile_guidance`、`project_instructions`、`append_system_prompt` | 运行内不变 |
| 4 | 工具清单 | 工具描述（仅 JSON 策略） | 降级时插入 |
| 5 | 易变 | `environment`、`todo` | 每次重建都可能变 |
| 6 | 工作流上下文 | 可选 `workflowContext` | 按运行传入 |
| 7 | 当前任务 | `== 当前任务 ==` + question | 每次运行 |

空 section 不会生成消息。当前 Go 实现每次重建完整消息列表，不做差分渲染或前缀缓存切分。

## 主提示词

`react.txt` / `react_think.txt` 均包含：身份（Persona 未配置时的默认身份）、输出契约（语言跟随用户、简洁优先、最终答案自包含）、工作流程与关键规则。

## API

`go/internal/prompts/prompts.go`：

```go
func SystemRules(thinking bool) string
// 返回 react.txt 或 react_think.txt（按思考模式）

func CoreFragments() string
// 优先级前言 + stance + autonomy + accountability

func CompilePersona(persona config.PersonaConfig) string
// 将 PersonaConfig 编译为 prompt fragment 文本

func JSONFormatSection() string
// 返回 JSON 输出格式指令

func EnvironmentBlock(cwd string, now time.Time) string
// 渲染 == 运行环境 == 块

func ProjectInstructions(cwd, globalPath string) string
// AGENTS.md 层级发现，渲染 == 项目指令 == 块

type Sections struct {
    Memory, Conversation, Skills, MCP string
    ProfileFragments, ProfileGuidance  string
    Project, Appendix                  string
    Environment, Todo                  string
}

func BuildSections(sections Sections) map[string]string
func AssembleMessages(systemRules, toolsDesc string, sections map[string]string,
    question, workflowContext string, includeToolsDesc bool) []map[string]any
```

`go/internal/prompts/eval_prompts.go`：

```go
func LoadEvalPrompt(name string) string
func EvalPromptNames() []string
```