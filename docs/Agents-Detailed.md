> 中文版（暂无英文版）

# 🤖 Agents 代理模块（详细版）

## 概述

AgentNexus 的代理系统分为两个 Go 包：

- `go/internal/react`：转移表驱动的有限状态机（FSM）、状态/事件类型、决策纯函数、模型能力与策略选择。
- `go/internal/agent`：`agent.Agent` 执行循环、`LLMClient`、工具调用、消息构建与事件发布。

**设计哲学**：6 个状态、14 条转移规则。状态只承载"需要等待外部输入、且同一事件在不同情境下需要不同处理"的地方；参数准备、JSON 解析、分类这些"做完下一步必然"的步骤一律收进纯函数（`agents/decisions.go`），避免转移表膨胀。

## 架构总览

```
用户输入: "帮我分析这段代码"
         │
         ▼
┌─────────────────────────────────────────────────────────────┐
│                    agent.Agent.Run()                         │
│                                                              │
│  ┌─────      ┌──────────────┐                              │
│  │INIT │─────>│ AWAIT_MODEL  │<──────────────┐              │
│  └─────┘      │ (auto-advance│               │              │
│               │  循环体)      │               │              │
│               └──────┬───────┘               │              │
│                      │                       │              │
│        TOOLS_REQUESTED│  ANSWER_READY  FAULT  │              │
│                      ▼                       │              │
│               ┌──────────────┐       ┌───────┴──────┐       │
│               │ EXECUTE_TOOL │       │   RECOVER    │       │
│               └──────┬───────┘       │ 重试/降档/兜底│       │
│        TOOLS_DONE ───┘               └───────┬──────┘       │
│        ANSWER_READY ──────────┐  ROUND_READY │ ABORT        │
│        FAULT ─────────────────┘              │              │
│                        ┌──────────────┐      ▼              │
│                        │   ANSWER     │   ┌──────┐          │
│                        │ (stop 钩子)  │   │ DONE │          │
│                        └──────┬───────┘   └──────┘          │
│                    ANSWER_VETOED │ (无条件)                  │
│                               └──────────────┘              │
└─────────────────────────────────────────────────────────────┘
```

## 核心类型

**文件**：`go/internal/react/types.go`

### CallingStrategy（调用策略）

实际任务按 `StrategyNativeTools → StrategyJSONMode → StrategyPromptJSON` 尝试；`StrategyPlainText` 保留为枚举值但不在 `SelectStrategy` 中自动选择。能力未知时优先尝试原生工具，会话内连续失败后由 `SessionCapabilityTracker` 禁用该特性。

| 策略 | 说明 | 触发条件 |
| --- | --- | --- |
| `StrategyNativeTools` | LLM 原生 tool_calls | tool_calling 已支持或未知（首选） |
| `StrategyJSONMode` | response_format=json_object + 文本解析 | 原生协议不可用，json_mode 已支持或未知 |
| `StrategyPromptJSON` | Prompt 指令输出 JSON + 文本解析 | 模型不支持结构化输出 |

```go
func SelectStrategy(sessionCaps *SessionCapabilityTracker, caps ModelCapabilities) CallingStrategy
```

`SessionCapabilityTracker.MarkFailed(feature, maxRetries)` 记录会话内失败；达到阈值后 `IsAvailable` 返回 false。`ModelCapabilities` 的字段包括 `SupportsToolCalling`、`SupportsJSONMode`、`SupportsJSONSchema`、`SupportsThinking`、`SupportsParallelToolCalls`、`SupportsVision`、`MaxContextTokens`、`MaxOutputTokens`、`ThinkingEffort` 等，`ProtocolAvailable` 把"明确支持"和"未知"都视为可尝试。

`agent.Agent` 在事件边界解析控制 JSON，只发布解码后的说明、答案和工具事件。普通原生文本继续流式输出；业务 JSON 和答案内的代码块保留原文。

### State（FSM 状态）

6 个状态，覆盖完整的 ReAct 循环：

| 状态 | 说明 |
| --- | --- |
| `StateInit` | 入口：构建 prompt、消息、记忆、选择协议档位 |
| `StateAwaitModel` | 一轮模型往返 + 把输出解释成标准化决策（`EventNone` auto-advance 自环即循环体） |
| `StateExecuteTool` | 执行整批工具，收集观察结果 |
| `StateRecover` | 所有"出问题了怎么办"的收口：重试 / 降档 / 兜底提取 / 终止 |
| `StateAnswer` | 交最终答案（FSM 保留 `EventAnswerVetoed` 回退路径） |
| `StateDone` | 终态 |

协议档位（`CallingStrategy`）不是状态——它是 `RunState.Strategy` 的内部属性。

### EventType（事件）

驱动状态转换的队列事件（8 个，返回值封闭集）：

| 事件 | 说明 |
| --- | --- |
| `EventStart` | 用户调用 `Run(ctx, question)` |
| `EventToolsRequested` | 解释器判定：模型要调工具 |
| `EventAnswerReady` | 解释器判定：这是最终答案（含兜底提取） |
| `EventFault` | 本轮输出不可用或致命错误 |
| `EventToolsDone` | 整批工具执行完成 |
| `EventRoundReady` | recover 决策：再来一轮模型调用 |
| `EventAbort` | 终止 |
| `EventAnswerVetoed` | FSM 保留的否决事件，回到 `StateAwaitModel`；当前 `agent.Agent` 不发射 |

`EventNone` 表示无事件自动转移。**旁路观测事件**（`Context.Emit`，不进队列）：当前实际发射 `EventToolStart`、`EventToolDone`、`EventStreamToken`、`EventStreamReasoning`、`EventAnswerThought`、`EventLoopWarning`、`EventBudgetReminder`、`EventAnswerFinalized`；`EventLLMCall`、`EventDriftSignal`、`EventCompaction`、`EventMemoryRefresh` 已在 `types.go` 定义但当前未发射。它们与队列事件共享同一个单调递增 `Seq`。

旧事件名（如 `EventToolsFound`、`EventAllToolsDone`、`EventLLMParamsReady`、`EventStopVetoed`、`EventNoTools`、`EventRetriesLeft`、`EventDegraded`）在 `types.go` 中保留为 **Go 常量别名**，按整数比较兼容下游代码。

## 转移表

**文件**：`go/internal/react/transitions.go`

14 条转移规则定义完整的状态机行为：

```go
var TransferTable = []Transition{
    {State: StateInit, Event: EventStart, Next: StateAwaitModel, Handler: "_on_init"},
    {State: StateAwaitModel, Event: EventNone, Next: StateAwaitModel, Handler: "_on_round"},
    {State: StateAwaitModel, Event: EventRoundReady, Next: StateAwaitModel, Handler: "_on_round_advance"},
    {State: StateAwaitModel, Event: EventToolsRequested, Next: StateExecuteTool, Handler: "_on_tools_requested"},
    {State: StateAwaitModel, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready"},
    {State: StateAwaitModel, Event: EventFault, Next: StateRecover, Handler: "_on_recover"},
    {State: StateExecuteTool, Event: EventToolsDone, Next: StateAwaitModel, Handler: "_on_round_advance"},
    {State: StateExecuteTool, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready"},
    {State: StateExecuteTool, Event: EventFault, Next: StateRecover, Handler: "_on_recover"},
    {State: StateRecover, Event: EventRoundReady, Next: StateAwaitModel, Handler: "_on_round_advance"},
    {State: StateRecover, Event: EventAnswerReady, Next: StateAnswer, Handler: "_on_answer_ready"},
    {State: StateRecover, Event: EventAbort, Next: StateDone, Handler: "_on_error_abort"},
    {State: StateAnswer, Event: EventAnswerVetoed, Next: StateAwaitModel, Handler: "_on_vetoed"},
    {State: StateAnswer, Event: EventNone, Next: StateDone, Handler: "_on_emit_answer"},
}
```

`NewStateMachine` 构建 `map[transitionKey]Transition` 并在初始化时拒绝重复的 `(state, event)`。`lookup` 先查精确事件，再回退到 `EventNone`。`RunLoop` 在启动前校验每个 handler 都存在，按队列顺序触发转移，并在进入 `StateDone` 后返回 `ctx.LastAnswer` 与 `ctx.Steps`。

## FSM 引擎

**文件**：`go/internal/react/fsm.go`

```go
type Handler func(*Context, *Event) []Event
type Observer func(*Event, State, State)

func NewStateMachine(table []Transition) (*StateMachine, error)
func (m *StateMachine) State() State
func (m *StateMachine) Subscribe(observer Observer)
func (m *StateMachine) RunLoop(initial Event, ctx *Context, handlers map[string]Handler) (*string, []AgentStep, error)
```

运行循环：

```go
m.state = StateInit
m.queue = append(m.queue, initial)

for {
    if err := raiseIfCancelled(ctx); err != nil { return ... }

    var event Event
    if len(m.queue) > 0 {
        event = m.queue[0]
        m.queue = m.queue[1:]
    } else {
        advanced, err := m.tryAutoAdvance(ctx, handlers)
        if err != nil || !advanced { break }
        continue
    }

    transition, ok := m.lookup(event.Type)
    if !ok { return ... }

    m.fire(transition, &event, ctx, handlers)
    if transition.Next == StateDone {
        return ctx.LastAnswer, ctx.Steps, nil
    }
}
```

`fire` 在调用 handler 前后检查取消信号，把 handler 返回的新事件写入队列，并填充 `StepID` / `Seq`。Observer 被逐个调用，单个 observer 的 panic 会被 recover，不影响状态机。

## agent.Agent 主类

**文件**：`go/internal/agent/agent.go`

```go
type Agent struct {
    Config       *config.Config
    Client       *LLMClient
    Registry     *tools.Registry
    Workspace    string
    MaxSteps     int
    AgentID      string
    Output       func(string)
    OnEvent      func(*react.Event, *react.State, *react.State)
    SkillContext string
    MCPContext   string
    Todo         *tools.TodoList
    Memory       *memory.Manager
    Hooks        *hooks.Manager
    PlanMode     func() bool
    // ... 更多字段
}

func New(cfg *config.Config, client *LLMClient, registry *tools.Registry, workspace string) *Agent
func (a *Agent) Run(ctx context.Context, question string) (*react.ReActResult, error)
```

### 关键属性

| 属性 | 说明 |
| --- | --- |
| `Client` | `LLMClient` 实例，持有模型、能力与重试状态 |
| `Registry` | `tools.Registry` 实例 |
| `MaxSteps` | 最大步数限制（默认从 `Config.MaxAgentSteps` 读取） |
| `Output` | 人类可读的流式/状态输出回调 |
| `OnEvent` | FSM 旁路事件订阅者（TUI/WebSocket 使用） |
| `SkillContext` | 当前 Skill 的上下文文本 |
| `MCPContext` | MCP 工具上下文，可通过 `MCPContextProvider` 实时刷新 |
| `Todo` | SQLite 持久化的待办列表 |
| `PlanMode` | 查询会话是否处于计划模式，人工确认由注册表发起 |
| `ContextRecorder` | 每步上下文快照回调 |

### 运行流程

1. `Run` 创建 `trace.Context`，触发 `user_prompt_submit` 与 `agent_start` 钩子；
2. `react.NewContext()` 初始化 `RunState`、`Strategy`、`CancelChecker`；
3. `react.NewStateMachine(react.TransferTable)` 后执行 `RunLoop`；
4. 若 `ctx.FatalError` 非空则返回错误（取消优先返回 `ctx.Err()`）；
5. 成功时触发 `agent_stop` 和 `agent_end`。成功、失败和取消都会关闭本轮追踪。

## LLM 策略模块

**文件**：`go/internal/agent/client.go`

### LLMClient.Think()

```go
func (c *LLMClient) Think(
    ctx context.Context,
    messages []domain.Message,
    tools []map[string]any,
    responseFormat map[string]any,
    thinking *bool,
    effort string,
    onToken llm.TokenFunc,
) Completion
```

- 只在 `SessionCapabilityTracker` 允许时下发 `tools` 与 `response_format`；
- `reasoning_effort` 由 `thinking` 与能力共同决定；
- 最多 `MaxRetries`（默认 3）次重试，瞬时错误按 `2^attempt` 秒退避并加抖动；
- 连续 3 次失败后，同一 provider/model 冷却 60 秒；
- `Complete(prompt)` 是单轮、无工具、无思考的便捷封装。

### 策略降级

`Agent.degradeAndContinue` 在收到 `unsupported_capability` 时调用 `SessionCapabilityTracker.MarkFailed`，重新执行 `SelectStrategy`，并在切到 JSON 类策略时重建初始消息块以恢复文本工具清单。降级超过 3 次直接 `EventAbort`。

## 工具执行模块

`go/internal/agent/tool_runner.go` 处理整批调用与每个工具的结果。`go/internal/tools/registry.go` 执行权限检查、审批和审计。`go/internal/app/plan.go` 校验并保存已批准的计划。

```go
func (a *Agent) onToolsRequested(ctx *react.Context, event *react.Event) []react.Event
func (r *Registry) InvokeContext(ctx context.Context, name string, params map[string]any, caller string) (any, error)
```

### 执行流程

```
先发出全批 EventToolStart，再依次处理每个调用
    │
    ▼
检查取消状态和计划模式
    │
    ▼
before_tool_call 钩子 (可阻断/修改参数)
    │
    ▼
Registry.InvokeContext
    RBAC → Enabled → Schema → 限流 → HITL → 超时 → 审计
    │
    ▼
after_tool_call / on_tool_error 钩子
    │
    ▼
EventToolDone + 观察消息 + AgentStep.ToolOutputs
```

取消或计划模式拦截的调用跳过钩子和注册表，仍然发出带原始 ID、风险级别和错误标记的完成事件。原生模型响应截断时，整批调用都不执行。下一次请求携带对应的失败消息，缺失和重复的调用 ID 在记录步骤前统一补齐。

### 关键特性

| 特性 | 说明 |
| --- | --- |
| 顺序执行 | 当前实现按模型给出的 tool_calls 顺序逐个执行，不做并行批处理 |
| 取消支持 | 逐个调用前检查取消状态，审批返回后在分派前再次检查。保留已完成的结果，跳过剩余调用 |
| 超时保护 | `ToolMeta.TimeoutSec` 默认 30 秒，超时结束等待，已启动的工具可能继续运行 |
| HITL | `RequireHITL` 工具须获明确批准。拒绝、超时和缺少通道都会产生失败事件 |
| 审计 | `AuditEnabled` 工具记录参数摘要、耗时、风险、HITL 决策与错误 |
| 计划模式 | 只允许 `ReadOnly` 工具。`exit_plan_mode` 要求完整计划获批且成功保存，随后才允许同批后续写入 |
| 钩子集成 | `before_tool_call` / `after_tool_call` / `on_tool_error` |
| 结果压缩 | `summarizeToolResult` 与 `formatToolForContext` 限制超长观察 |

## Prompt 构建模块

**文件**：`go/internal/agent/agent.go`（`buildMessages`）与 `go/internal/prompts/prompts.go`

| 函数 | 说明 |
| --- | --- |
| `prompts.SystemRules(thinking bool)` | 选择 `react.txt` 或 `react_think.txt` |
| `prompts.CoreFragments()` | 优先级前言 + stance/autonomy/accountability |
| `prompts.CompilePersona(config.PersonaConfig)` | 将 Persona 编译为文本 |
| `prompts.BuildSections(prompts.Sections{...})` | 构建命名 section 字典 |
| `prompts.AssembleMessages(...)` | 按稳定→易变顺序组装消息 |
| `Agent.buildMessages(ctx, question)` | 注入记忆、Skill、MCP、项目指令、环境、todo、附件和图片 |

## JSON 辅助模块

**文件**：`go/internal/jsonx/jsonx.go`

| 函数 | 说明 |
| --- | --- |
| `Normalize(text string)` | 中文引号/逗号/冒号等归一化为 ASCII |
| `Parse(raw string)` | 多级修复后解析并调用 `Classify` |
| `TryFix(text string)` | 截取最外层 `{...}`、修尾逗号、修复字符串内部换行 |
| `Classify(data any)` | 归类为 `tool_call` / `answer` / `error` |
| `ExtractAnswer(text string)` | 从解析结果或 `"answer"` 字段提取答案 |

`react.InterpretNative` 与 `react.InterpretJSON` 消费解析结果，返回 `ModelDecision`（`tools` / `answer` / `fault`）。`RetryGateDecision` 根据 `JSONRetries` 与 `MaxJSONRetries` 决定继续 `round` 还是 salvage 成答案。

## 设计模式

| 模式 | 应用 |
| --- | --- |
| **State Machine** | 6 状态 × 14 转移规则的 FSM |
| **Transfer Table** | `react.TransferTable` 驱动，非硬编码 if-else |
| **Strategy Pattern** | 三级 `CallingStrategy` 降级 |
| **Observer** | `StateMachine.Subscribe` 与 `Agent.OnEvent` |
| **Command** | 每条转移规则对应一个 handler |
| **Chain of Responsibility** | 命令钩子按顺序执行，可阻断 |

## 模块依赖关系

```
agent.Agent (go/internal/agent/agent.go)
    ├── react.StateMachine (go/internal/react/fsm.go)
    │       └── react.TransferTable (go/internal/react/transitions.go)
    ├── react.SelectStrategy / ModelCapabilities (go/internal/react/types.go)
    ├── agent.LLMClient (go/internal/agent/client.go)
    │       └── llm.Provider (go/internal/llm)
    ├── tools.Registry (go/internal/tools/registry.go)
    ├── prompts (go/internal/prompts)
    ├── jsonx (go/internal/jsonx)
    ├── hooks.Manager (go/internal/hooks)
    ├── trace.Manager (go/internal/trace)
    ├── observability (go/internal/observability)
    └── memory.Manager (go/internal/memory)
```