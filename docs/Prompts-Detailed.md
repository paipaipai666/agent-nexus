> 中文版（暂无英文版）

# 💬 Prompts 提示词模块（详细版）

## 概述

`go/internal/prompts` 管理 Agent 的系统提示词、行为片段、Persona 编译、运行环境块、项目指令与评估模板。记忆和 RAG 的专用提示词由各自包通过 `go:embed` 管理。

## 模块结构

```text
go/internal/prompts/
├── prompts.go            # 系统规则、行为片段、Persona、环境块、项目指令、section 组装
├── eval_prompts.go       # 评估模板加载
├── os_windows.go         # Windows 系统名称/版本
├── os_other.go           # 其他系统名称/版本
└── assets/
    ├── react.txt
    ├── react_think.txt
    ├── stance.txt
    ├── autonomy.txt
    ├── accountability.txt
    └── eval_*.txt
```

另外：

- `go/internal/memory/assets/` 存放 `memory_extract.txt`、`memory_gate.txt`、`memory_segment_summarize.txt`；
- `go/internal/rag/assets/` 存放 `rag_query_rewrite.txt`、`rag_multi_query.txt`、`rag_hyde.txt`。

## 核心函数

```go
func SystemRules(thinking bool) string
func CoreFragments() string
func CompilePersona(persona config.PersonaConfig) string
func JSONFormatSection() string
func EnvironmentBlock(cwd string, now time.Time) string
func ProjectInstructions(cwd, globalPath string) string
func BuildSections(sections Sections) map[string]string
func AssembleMessages(systemRules, toolsDesc string, sections map[string]string,
    question, workflowContext string, includeToolsDesc bool) []map[string]any
func LoadEvalPrompt(name string) string
func EvalPromptNames() []string
```

### SystemRules

按 `thinking` 选择 `assets/react_think.txt` 或 `assets/react.txt`，统一换行并去掉末尾空行。

### CoreFragments

返回优先级前言与三个行为片段的组合：

```text
== 准则优先级 ==
1. 安全约束 > 用户操作边界 > 核心准则 > 问责机制
...
```

空片段会被跳过，片段之间用空行分隔。

### CompilePersona

把 `config.PersonaConfig` 编译为文本，只输出已配置的字段：

```text
== Persona ==
你的名字是 Nexus。...
你的角色：开发搭档。...
沟通风格：直接、简洁。...
当前关注：
- AgentNexus：v0.2.0 发布
```

没有配置时返回空字符串，调用方跳过注入。

### EnvironmentBlock

渲染操作系统、工作目录、终端与当前时间。终端优先取 `TERM_PROGRAM`，其次 `TERM`，都没有时为 `unknown`。

### ProjectInstructions

按从低到高的优先级收集：

1. `globalPath` 或 `~/.agentnexus/AGENTS.md`；
2. 从文件系统根到 `cwd` 每一级的 `AGENTS.md`。

每个文件用 `<project_instructions path="...">...</project_instructions>` 包裹；单文件超过 8000 字符截断，总预算 20000 字符，超出时从低优先级开始丢弃。

### BuildSections / AssembleMessages

`Sections` 字段：

| 字段 | section 键 | 分组 |
| --- | --- | --- |
| `Memory` | `memory` | memory |
| `Conversation` | `conversation` | conversation |
| `Skills` | `skills` | static |
| `MCP` | `mcp` | static |
| `ProfileFragments` | `profile_fragments` | static |
| `ProfileGuidance` | `profile_guidance` | static |
| `Project` | `project_instructions` | static |
| `Appendix` | `append_system_prompt` | static |
| `Environment` | `environment` | volatile |
| `Todo` | `todo` | volatile |

`AssembleMessages` 的消息顺序：

1. 系统规则；
2. `memory`；
3. `conversation`；
4. 静态 section 组；
5. `== 可用工具 ==`（`includeToolsDesc` 为 true 时）；
6. 易变 section 组；
7. 可选 `workflowContext`；
8. `== 当前任务 ==` + question。

## 使用方式

```go
rules := prompts.SystemRules(agent.Client.Caps.SupportsThinking)
fragments := prompts.CoreFragments()
persona := prompts.CompilePersona(cfg.Persona)
env := prompts.EnvironmentBlock(workspace, time.Now())
project := prompts.ProjectInstructions(workspace, "")

sections := prompts.BuildSections(prompts.Sections{
    Memory:       memoryContext,
    Conversation: conversation + "\n\n" + persona + "\n\n" + fragments,
    Skills:       skillContext,
    MCP:          mcpContext,
    Project:      project,
    Appendix:     cfg.AppendSystemPrompt,
    Environment:  env,
    Todo:         todoContext,
})
messages := prompts.AssembleMessages(rules, toolsDesc, sections, question, "", includeToolsDesc)
```

## 与记忆/RAG 提示词的关系

记忆与 RAG 包直接嵌入自己的模板并在包内使用，不经过 `prompts` 包：

| 包 | 模板 | 使用位置 |
| --- | --- | --- |
| `memory` | `memory_extract.txt` | 长期记忆提取 |
| `memory` | `memory_gate.txt` | 记忆写入门控 |
| `memory` | `memory_segment_summarize.txt` | 分段压缩 |
| `rag` | `rag_query_rewrite.txt` | 查询改写 |
| `rag` | `rag_multi_query.txt` | 多查询扩展 |
| `rag` | `rag_hyde.txt` | HyDE 假设文档 |

## 模块依赖关系

```text
prompts
    └── config.PersonaConfig
    └── assets/*.txt (go:embed)

使用方:
    ├── agent/agent.go       # SystemRules, CoreFragments, CompilePersona,
    │                        # EnvironmentBlock, ProjectInstructions,
    │                        # BuildSections, AssembleMessages, JSONFormatSection
    ├── eval/                # 评估逻辑；eval_*.txt 模板由 prompts 统一嵌入
    ├── memory/              # 自带 assets
    └── rag/                 # 自带 assets
```