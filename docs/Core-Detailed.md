> 中文版（暂无英文版）

# ⚙️ Core 核心模块（详细版）

## 概述

Go 版本没有单一的 `core` 包；基础设施能力分散在职责明确的 `internal` 包中：

| 包 | 文件 | 职责 |
| --- | --- | --- |
| `internal/config` | `types.go`, `load.go`, `defaults.go`, `paths.go`, `validate.go`, `write.go` | 配置结构、YAML 加载、环境变量覆盖、校验与路径 |
| `internal/agent` | `client.go` | `LLMClient`：模型解析、能力检测、流式调用与重试 |
| `internal/llm` | `provider.go`, `openai.go`, `anthropic.go` | OpenAI 兼容与 Anthropic Messages 传输层 |
| `internal/capabilities` | `discovery.go`, `runtime.go` | 能力探测缓存与 tools/skills/MCP 运行时重载 |
| `internal/hooks` | `hooks.go` | 命令钩子的发现、信任、执行与 journal |
| `internal/pii` | `pii.go` | PII 检测与脱敏 |
| `internal/trace` | `trace.go` | 运行 Span 采集与 JSONL 落盘 |
| `internal/observability` | `stats.go`, `alerting.go`, `audit_log.go`, `drift.go` | 统计、告警、审计日志与漂移检测 |
| `internal/jsonx` | `jsonx.go` | 容错 JSON 解析与修复 |
| `internal/domain` | `message.go` | 消息、工具调用、Usage 等共享类型 |

## config — 全局配置

### 核心类型：Config

`Config` 是一个普通 Go 结构体，字段带 `yaml` / `json` tag，由 YAML 解码与环境变量覆盖共同填充。

```go
type Config struct {
    LLMAPIKey string
    Modules   ModulesConfig

    LLMModelID          string
    LLMBaseURL          string
    LLMTimeout          int
    ModelToolCalling    *bool
    ModelJSONMode       *bool
    ModelThinking       *bool
    ModelThinkingEffort string
    // ... Provider、MCP、RAG、Memory、Shell、Skills、Wiki、Persona 等字段
}
```

主要子结构：

| 类型 | 说明 |
| --- | --- |
| `ModulesConfig` | `agent` / `short_term` / `long_term` / `wiki` / `evaluation` / `observability` 的选择字段 |
| `LLMProvider`, `ModelEntry`, `ModelOverride` | 多 provider、多模型与逐模型覆盖 |
| `MCPServerConfig` | 传输、工具过滤、自动上下文、健康检查、风险与 HITL |
| `HookConfig` | 事件、命令、matcher、超时、失败策略 |
| `PersonaConfig`, `PersonaProject` | Agent 名称、身份、语气与关注项目 |
| RAG 设置 | 以 `Config` 的 RAG 前缀字段表达，不单独建结构 |

### 函数

| 函数 | 说明 |
| --- | --- |
| `Load()` | 读取配置目录的 `config.yaml`，应用环境变量，`Finalize` 后返回 |
| `LoadYAML(path)` | 读取 YAML 为 `map[string]any`；文件不存在时返回空 map |
| `FromMap(data, dir)` | 从 map 构建 `Config`，处理 `modules.wiki` 与 `wiki_enabled` 兼容 |
| `Default()` | 返回带默认值的 `Config` |
| `(*Config).Finalize(dir)` | 归一化取值、填充默认路径并调用 `Validate` |
| `(*Config).Validate()` | 校验数值范围、URL、思考强度、shell 后端、MCP 与钩子字段 |
| `WriteYAML(path, data)` | 写回 YAML |
| `HomeDir()` | 返回 `AGENTNEXUS_HOME` 或 `~/.agentnexus` |
| `ConfigDir()` / `ConfigPath()` | 配置目录与 `config.yaml` 完整路径 |
| `DefaultPaths(dir)` | 计算 `memory.db`、`rag_catalog.db`、`traces` 等默认路径 |

### 环境变量

`Load()` 支持 `AGENTNEXUS_` 前缀覆盖顶层配置键，例如：

```text
AGENTNEXUS_LLM_MODEL_ID=deepseek/deepseek-chat
AGENTNEXUS_MAX_AGENT_STEPS=30
AGENTNEXUS_SHELL_ENABLED=true
```

规则：

- 变量名去掉 `AGENTNEXUS_` 后转为小写，与 YAML 字段名匹配；
- 已在 `config.yaml` 中显式出现的键不会被环境变量覆盖；
- 值按目标字段类型解析为 string / bool / int / slice 等。

### 模型解析

`(*Config).ActiveProfile()` 返回 `(modelID, baseURL, apiKey, timeout)`。`FindModel(selector)` 支持 `provider/model` 形式；`FindModelOverride(modelID, baseURL)` 返回逐模型覆盖。`JudgeProfile()` 在未单独配置 Judge 时回退到活动模型。

## agent — LLM 客户端

**文件**：`go/internal/agent/client.go`

```go
type LLMClient struct {
    Provider   llm.Provider
    Model      string
    APIKey     string
    BaseURL    string
    Timeout    int
    Caps       agents.ModelCapabilities
    Tracker    *agents.SessionCapabilityTracker
    MaxRetries int
    // LastUsage / LastError / LastToolCalls / LastReasoning / LastTruncated ...
}

func NewLLMClient(cfg *config.Config) *LLMClient
func (c *LLMClient) Think(ctx context.Context, messages []domain.Message, tools []map[string]any,
    responseFormat map[string]any, thinking *bool, effort string, onToken llm.TokenFunc) Completion
func (c *LLMClient) Complete(prompt string) (string, error)
```

关键特性：

| 特性 | 说明 |
| --- | --- |
| Provider 选择 | `llm.SelectProvider(baseURL)`：包含 `anthropic.com` 走 Anthropic，否则走 OpenAI 兼容 |
| 流式输出 | Provider 内部始终使用 SSE 流式请求，`onToken` 接收文本/推理增量 |
| 重试 | `MaxRetries` 默认 3；仅对瞬时错误按 `2^attempt` 秒指数退避并加随机抖动 |
| 冷却 | 同一 `provider/model` 连续 3 次失败后冷却 60 秒 |
| 能力门控 | 只在 `SessionCapabilityTracker` 允许时下发 tools / response_format |
| 思考模式 | 由能力、`thinking` 参数与 `model_thinking_effort` 共同决定 `reasoning_effort` |
| 截断检测 | `llm.StreamResult.Truncated()` 检查 `length` / `max_tokens` |
| 钩子 | 钩子由 `agent.Agent` 在运行边界调用，`LLMClient` 本身不触发 |

## capabilities — 模型能力与运行时重载

### 能力探测

**文件**：`go/internal/capabilities/discovery.go`

```go
type Evidence struct {
    Values           map[string]bool
    TransientFailure bool
}
type Snapshot struct {
    Status     string
    Result     map[string]bool
    RetryAfter float64
}

func NewDiscovery(model, baseURL, apiKey string, configuration map[string]any) *Discovery
func (d *Discovery) Snapshot() Snapshot
func (d *Discovery) Ensure(ctx context.Context, loader func(context.Context) Evidence, force bool) Snapshot
func (d *Discovery) Start(ctx context.Context, loader func(context.Context) Evidence, force bool) Snapshot
func Probe(ctx context.Context, provider llm.Provider, model, apiKey, baseURL string, timeout int, record func(string, bool)) Evidence
```

- 证据按 `model + 规范化 baseURL + API key 哈希` 缓存到 `~/.agentnexus/capability-cache/<hash>.json`；
- 探测特性包括 `tool_calling`、`json_mode`、`json_schema`、`parallel_tool_calls`、`thinking`、`stream_options`；
- 瞬时失败写入 `RetryAfter`（默认 30 秒退避），不会把"网络错误"误记为"不支持"；
- `agent.DetectCapabilities` 的优先级为：**用户配置覆盖 > 探测证据 > 包内默认值**；
- `ModelCapabilities` 默认保守（`DefaultCapabilities`），未知特性通过 `UnknownFeatures` 保持"可尝试"。

### 运行时重载

**文件**：`go/internal/capabilities/runtime.go`

```go
type Runtime struct {
    Path string
    States map[string]State
    SkillEnabled map[string]bool
    MCPEnabled map[string]bool
    Hooks RuntimeHooks
}

func NewRuntime(home string, raw map[string]any) *Runtime
func (r *Runtime) Snapshot() map[string]any
func (r *Runtime) Reload(kind string) map[string]string
func (r *Runtime) RefreshIfStale() map[string]string
func (r *Runtime) Enable(kind, name string) map[string]string
func (r *Runtime) Disable(kind, name string) map[string]string
```

`kind` 取值 `tools` / `skills` / `mcp`；`RuntimeHooks` 提供对应的装载与卸载回调。状态持久化在 `config.yaml` 的 `capabilities` 区块。

## hooks — 命令钩子

**文件**：`go/internal/hooks/hooks.go`

```go
type Loaded struct {
    Config      config.HookConfig
    Source      string
    SourcePath  string
    Fingerprint string
    Trusted     bool
}

type Result struct {
    Blocked bool
    Reason  string
    Records []Record
    Context string
    Payload map[string]any
}

func NewManager(cfg *config.Config, home, workspace string) *Manager
func (m *Manager) Discover(includeUntrusted bool) ([]Loaded, []string)
func (m *Manager) Run(event string, payload map[string]any) Result
func (m *Manager) Journal(limit int) []Record
func (m *Manager) Approve(fingerprint string) error
func (m *Manager) Revoke(fingerprint string) error
```

### 来源与信任

钩子从三处发现：

1. `config.yaml` 的 `hooks` 数组；
2. `~/.agentnexus/hooks.yaml`；
3. `<workspace>/.agentnexus/hooks.yaml`。

项目级钩子默认需要信任（`hook_trust: strict`）；`bypass` 跳过信任检查。每个钩子按来源路径与配置计算 fingerprint，信任记录写入 `~/.agentnexus/hook_trust.json`。

### 执行协议

- 通过 `cmd /c`（Windows）或 `sh -c`（其他系统）执行配置的命令；
- 工作目录为 workspace，环境变量经过白名单过滤；
- stdin 接收 JSON：`hook_event`、`session_id`、`workspace`、`payload`、`abort_supported`；
- stdout 可返回 JSON：`context`（注入上下文字符串）与 `payload`（更新载荷）；
- 退出码 `2` 且事件可中断时阻断操作；`0` 成功；其他为错误；
- 超时默认 10 秒；超时与失败会写入 journal。`on_failure` 只参与配置校验，当前执行器不会据此改变阻断行为。

### 可中断事件

`isInterceptable` 认可：

- 所有 `before_*` 事件；
- `user_prompt_submit`；
- `agent_stop`；
- `permission_request`。

当前 Agent 实际触发的事件包括 `user_prompt_submit`、`agent_start`、`agent_stop`、`agent_end`、`before_tool_call`、`after_tool_call`、`on_tool_error`。其他事件字符串可以被配置，但只有代码调用 `Manager.Run` 时才会执行。

## pii — PII 检测与脱敏

**文件**：`go/internal/pii/pii.go`

| 类型 | 正则 |
| --- | --- |
| 邮箱 | `([\w.-])[\w.-]+@([\w.-]+\.\w+)` |
| 手机号 | `\b(1[3-9]\d)\d{4}(\d{4})\b` |
| API Key | `(sk-)[A-Za-z0-9]{32,}` |
| 银行卡 | `\b(\d{4})\d{7,11}(\d{4})\b` |

```go
func Contains(text string) bool
func Mask(text string) string
```

`Mask` 保留可识别前缀/后缀，中间用 `*` 替换。

## trace 与 observability

### trace

**文件**：`go/internal/trace/trace.go`

`trace.Manager` 按天写入 JSONL Span：

```go
func NewManager(dir string, retentionDays int) *Manager
func (m *Manager) Start(task string, metadata map[string]any) *Context
func (m *Manager) StartSpan(ctx *Context, name string, input map[string]any) *Span
func (m *Manager) EndSpan(ctx *Context, span *Span, output, metadata map[string]any)
func (m *Manager) End(ctx *Context)
```

`agent.Agent` 为每次运行创建根 trace，并为 LLM 调用与工具调用创建子 Span；Span 记录输入、输出、状态、耗时与 token 用量。

### observability

**文件**：`go/internal/observability/*.go`

| 文件 | 能力 |
| --- | --- |
| `stats.go` | `ComputeStats(tracesDir, days)` 聚合任务数、token、成本、延迟、缓存命中 |
| `alerting.go` | `AlertManager`、`AlertRule`、`AlertChannel`；默认规则覆盖成本超限、工具失败激增、任务成功率与漂移 |
| `audit_log.go` | `ThreadSafeAuditLog` 与全局审计入口 |
| `drift.go` | `DriftDetector` 检测目标漂移、重复步骤、子任务越界、证据未使用等信号 |
| `alerts.go` | 从 traces 目录读取最近的告警记录 |

## 模块依赖关系

```
config
    ├──→ agent.LLMClient
    │       ├──→ llm.Provider (OpenAI / Anthropic)
    │       ├──→ capabilities.Discovery
    │       ├──→ agents.ModelCapabilities
    │       └──→ trace.Manager
    ├──→ capabilities.Runtime
    ├──→ hooks.Manager
    └──→ pii

agent.Agent
    ├──→ agents (FSM / decisions)
    ├──→ tools.Registry
    ├──→ prompts
    ├──→ hooks.Manager
    └──→ observability
```