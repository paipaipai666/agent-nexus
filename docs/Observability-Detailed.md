> 中文版（暂无英文版）

# 📊 Observability 可观测性模块（详细版）

## 概述

`go/internal/trace` 与 `go/internal/observability` 共同提供结构化追踪、Token 统计、审计日志、告警和漂移检测。Server、CLI、TUI 都直接读取同一份 JSONL Trace 与 SQLite 数据，不经过额外的可观测性服务。

## 模块结构

| 文件 | 职责 |
| --- | --- |
| `trace/trace.go` | Span / Context / Manager，JSONL 写入与读取 |
| `observability/stats.go` | Token、成本、延迟、成功率聚合 |
| `observability/audit_log.go` | 线程安全内存审计日志 |
| `observability/alerts.go` | 告警记录读取（JSONL） |
| `observability/alerting.go` | 告警规则、通道、AlertManager |
| `observability/drift.go` | 漂移检测器与报告 |

## Trace 系统

### 核心类型

```go
type Span struct {
    TraceID      string         `json:"trace_id"`
    SpanID       string         `json:"span_id"`
    ParentSpanID string         `json:"parent_span_id"`
    Name         string         `json:"name"`
    StartTime    float64        `json:"start_time"`
    EndTime      float64        `json:"end_time"`
    LatencyMS    float64        `json:"latency_ms"`
    Input        map[string]any `json:"input"`
    Output       map[string]any `json:"output"`
    Metadata     map[string]any `json:"metadata"`
}

type Context struct {
    TraceID string
    Spans   []*Span
}

type Manager struct {
    Dir           string
    RetentionDays int
}

func NewManager(dir string, retentionDays int) *Manager
func (m *Manager) Start(task string, metadata map[string]any) *Context
func (m *Manager) StartSpan(ctx *Context, name string, input map[string]any) *Span
func (m *Manager) EndSpan(ctx *Context, span *Span, output, metadata map[string]any)
func (m *Manager) End(ctx *Context)
func ReadSpans(dir string, days int) []Span
```

`Start` 创建根 span，`Name` 固定为 `task`，`input.task` 截断 5000 字符。`StartSpan` 自动把当前栈顶作为父 span；`EndSpan` 计算 `latency_ms`、弹栈并立即追加写入文件。`End` 关闭栈中剩余 span。

### Trace 输出

文件按天轮转：`~/.agentnexus/traces/{YYYY-MM-DD}.jsonl`。单文件达到 100MB 后写入 `{date}_{n}.jsonl`。每行一个 span：

```json
{"trace_id":"a1b2c3d4","span_id":"e5f6a7b8","parent_span_id":"","name":"task","start_time":1760000000.0,"end_time":1760000001.5,"latency_ms":1500.0,"input":{"task":"Hello"},"output":{},"metadata":{"status":"ok"}}
```

没有父 span 且名称不是 `task` 的 span 在写入时 `trace_id` 会被改为 `orphan`。

### Span 语义

| span | 输入 | 输出 | metadata |
| --- | --- | --- | --- |
| `task` | `task` | 由调用方决定 | 调用方 metadata |
| `llm` | `model`、`messages_count`、`strategy` | `text_preview`、`tool_count` | `status`、`model`、`input_tokens`、`output_tokens`、`cache_hit_tokens`、`cache_miss_tokens`、`tools` |
| `tool` | `tool_name`、`caller` | `result_summary` | `status` |

### span 树示例

```text
trace_id: a1b2c3d4
└── task (1500ms)
    ├── llm (800ms)  model=deepseek-v4-flash, 120+40 tok
    └── tool (50ms)  tool_name=file_read
```

## Token 统计

### ComputeStats

```go
func ComputeStats(tracesDir string, days int) map[string]any
```

扫描指定天数内的 span，返回：

| 键 | 说明 |
| --- | --- |
| `total_tasks` / `task_success_count` / `task_success_rate` | `task` span 数量与成功率 |
| `total_input_tokens` / `total_output_tokens` / `total_cost_cny` | Token 与成本 |
| `avg_latency_ms` / `p95_latency_ms` / `max_latency_ms` | 任务延迟 |
| `tool_total_count` / `tool_error_count` / `tool_failure_rate` | 工具调用与失败率 |
| `total_cache_hit_tokens` / `total_cache_miss_tokens` / `cache_hit_rate` | Prompt cache |
| `by_model` | 按模型聚合 Token、成本与 `llm` span 数 |
| `by_date` | `ComputeStats` 返回空映射；`GET /api/stats` 另行填充分日数据 |
| `avg_retries` / `cache_saved_cost_cny` | 当前固定为 0 |

成本公式固定：`(inputTokens*10 + outputTokens*30) / 1e6`，单位为 CNY，不读取模型定价表。`GET /api/stats` 额外返回 `p99_latency_ms`、`cost_per_query` 与按日期成本，`nexus stats` 在终端打印任务数、成功率、Token、成本、延迟、工具失败率、cache 命中率与按模型表格。

## 审计日志

### ThreadSafeAuditLog

```go
type ThreadSafeAuditLog struct { /* entries, persistDir */ }

func NewAuditLog(persistDir string) *ThreadSafeAuditLog
func (l *ThreadSafeAuditLog) Append(entry map[string]any)
func (l *ThreadSafeAuditLog) Copy() []map[string]any
func (l *ThreadSafeAuditLog) Len() int
```

`Append` 在内存中追加；若 `persistDir` 非空，同时写入 `audit_{date}.jsonl`。包级 `AppendAudit` / `GetAuditLog` 使用一个未配置持久化目录的全局实例。

### Tool Registry 审计

`tools.Registry.InvokeContext` 为开启审计的工具生成 `tools.AuditEntry`。

```go
type AuditEntry struct {
    ToolName      string  `json:"tool_name"`
    Caller        string  `json:"caller"`
    Params        string  `json:"params"`
    ResultSummary string  `json:"result_summary"`
    DurationMS    float64 `json:"duration_ms"`
    HITLTriggered bool    `json:"hitl_triggered"`
    Error         *string `json:"error"`
    Timestamp     float64 `json:"timestamp"`
    RiskLevel     string  `json:"risk_level"`
    Status        string  `json:"status"`
    Gate          string  `json:"gate"`
    SchemaValid   string  `json:"schema_validation"`
    HITLDecision  string  `json:"hitl_decision"`
}
```

`Status` 取值为 `ok`、`blocked` 或 `error`。`Gate` 记录拦截或失败的关卡，包括 `rbac`、`enabled`、`schema`、`rate_limit`、`review`、`hitl`、`cancelled`、`timeout` 和 `panic`。成功时 `Gate` 为空。`SchemaValid` 在校验通过时为 `passed`，失败时为 `failed`，未到达校验时为空。

`NewSessionRegistry()` 在写入时隐藏参数、结果及错误正文。父子代理通过 `NewChildRegistry()` 共享同一份审计历史，工具清单、权限和限流仍各自独立。`RecentAudit` 从最多 256 条记录中按工具名筛选。TUI 读取当前会话，`GET /api/audit?session_id=…` 只读取指定会话。独立使用 `NewRegistry()` 时仍按键脱敏，兼容原有调用方。

## 告警系统

### AlertManager

```go
type AlertRule interface{ Check(metrics map[string]any) *Alert }
type AlertChannel interface{ Send(alert Alert) }

type AlertManager struct { /* rules, channels, history, max */ }

func NewAlertManager() *AlertManager
func (m *AlertManager) AddRule(rule AlertRule)
func (m *AlertManager) AddChannel(channel AlertChannel)
func (m *AlertManager) Evaluate(metrics map[string]any) []Alert
func (m *AlertManager) Emit(alert Alert)
func (m *AlertManager) History() []Alert
func (m *AlertManager) GetHistory(days int, severity string) []Alert
func SetupDefaultAlerts(tracesDir string, manager *AlertManager) *AlertManager
```

`Evaluate` 对每条规则做 panic 保护（`recover`），命中后补时间戳、写入历史并发送到所有通道。历史上限 1000 条。

### 内置规则

| 规则 | 字段 | 条件 | 严重度 |
| --- | --- | --- | --- |
| `CostExceedRule` | `ThresholdCNY` | 成本 > 阈值（默认 10） | warning |
| `ToolFailureSpikeRule` | `Threshold` | 调用数 ≥ 5 且失败率 > 0.3 | warning |
| `TaskSuccessRateRule` | `Threshold` | 任务数 ≥ 3 且成功率 < 0.7 | critical |
| `DriftCriticalRule` | — | `drift_critical_count` > 0 | critical |

### 通道

| 通道 | 行为 |
| --- | --- |
| `ConsoleAlertChannel` | `[ALERT] <SEVERITY>: <message>` 输出到 stdout |
| `LogAlertChannel` | 追加 JSON 到构造目录下的 `alerts_{date}.jsonl` |

### 告警读取

`ReadAlerts(home, days, severity)` 读取 `home/alerts/alerts_{date}.jsonl`，按时间戳倒序返回。CLI `nexus alerts` 与 `GET /api/alerts` 使用该函数。

## 漂移检测

### 类型

```go
type DriftSignal struct {
    SignalType DriftSignalType `json:"signal_type"`
    Severity   string          `json:"severity"`
    Detail     string          `json:"detail"`
    Evidence   map[string]any  `json:"evidence"`
    StepIndex  int             `json:"step_index"`
    Timestamp  float64         `json:"timestamp"`
}

type DriftReport struct {
    TraceID             string        `json:"trace_id"`
    Signals             []DriftSignal `json:"signals"`
    GoalRelevanceScores []float64     `json:"goal_relevance_scores"`
    RepeatedStepCount   int           `json:"repeated_step_count"`
    SubtaskOverrunCount int           `json:"subtask_overrun_count"`
    CheckedAtSteps      []int         `json:"checked_at_steps"`
}

type DriftDetector struct { OriginalGoal string; MaxSteps int; /* ... */ }

func NewDriftDetector(originalGoal string, maxSteps int) *DriftDetector
func (d *DriftDetector) RecordStep(stepIndex int, toolName, paramsHash, goal, toolResult string)
func (d *DriftDetector) Check(stepIndex int, currentGoal string) []DriftSignal
func (d *DriftDetector) Report() DriftReport
```

### 检测规则

| 信号 | 规则 |
| --- | --- |
| `goal_drift` | `KeywordOverlap(current, original)` < 0.15；< 0.05 为 critical |
| `repeated_steps` | 连续 3 次相同工具调用，或单工具占比过高 |
| `subtask_overrun` | `stepIndex / MaxSteps > 0.5` |
| `goal_rewrite` | `KeywordOverlap(current, original)` < 0.3 |
| `unused_evidence` | 最近的工具结果包含错误/异常文本，后续步骤未引用 |

`DriftReport.Passed()` 在所有信号都非 critical 时返回 true。检测器是库组件，默认 agent 循环未接入；需要调用方在每步显式 `RecordStep` / `Check`。

## 模块依赖

```text
trace.Manager
    └── Span / Context

observability.ComputeStats ──► trace.ReadSpans
observability.ReadAlerts    ──► ~/.agentnexus/alerts/*.jsonl
observability.AlertManager  ──► AlertRule + AlertChannel
observability.DriftDetector ──► KeywordOverlap / DriftReport

tools.Registry ──► AuditEntry（内存）
app.Runtime    ──► Audit 快照 / Health / Stats
```