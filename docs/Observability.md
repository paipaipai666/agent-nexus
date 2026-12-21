> **[中文](Observability.md) | [English](Observability.en.md)**

# 📈 可观测性

AgentNexus 的可观测性围绕**七大观测对象**设计：目标、计划、上下文、工具、状态、成本、评估。实现位于 `go/internal/trace`（采集与存储）与 `go/internal/observability`（统计、审计、告警、漂移），并由 CLI、HTTP API、桌面端与 TUI 共同暴露。

## 架构总览

| 层 | 实现 | 说明 |
| --- | --- | --- |
| Trace 采集 | `trace.Manager` | `task` / `llm` / `tool` 三类 span，结束即落盘 |
| 事件存储 | `~/.agentnexus/traces/*.jsonl` + SQLite | Trace JSONL；会话事件与上下文快照写入 `memory.db` |
| 指标计算 | `observability.ComputeStats` / `GET /api/stats` | Token、成本、延迟、成功率、工具失败率、Prompt cache |
| 审计 | `tools.Registry` 内存审计 + Trace `tool` span | `GET /api/audit`、`nexus audit`、TUI |
| 告警 | `observability.AlertManager` + `~/.agentnexus/alerts/*.jsonl` | 规则引擎与告警历史 |
| 健康检查 | `Runtime.Health()` / `GET /health` | 六项子系统 readiness |
| 会话时间线 | `session_events` / `context_snapshots` | 单会话逐步动作与模型上下文 |

## Trace 系统

- **存储**：`~/.agentnexus/traces/{YYYY-MM-DD}.jsonl`，按日期分文件；单文件超过 100MB 后写入 `{date}_{n}.jsonl`。
- **写入时机**：每个 span 在 `EndSpan` 结束时立即追加一行 JSON，无退出时批量 flush。
- **留存**：配置项 `trace_retention_days` 默认 30；`trace.Manager` 保存该值，当前不自动删除旧文件。
- **生命周期**：`Tracer.Start(task, metadata)` 创建根 `task` span → `StartSpan` / `EndSpan` 记录子 span → `End` 关闭剩余 span。

### Span 类型

| Span | 来源 | 记录内容 |
| --- | --- | --- |
| `task` | 根 span | `input.task`（截断 5000 字符）、调用方传入的 metadata |
| `llm` | 每次模型调用 | 输入 `model`、`messages_count`、`strategy`；输出 `text_preview`（500 字符）、`tool_count`；metadata：`status`、`model`、`input_tokens`、`output_tokens`、`cache_hit_tokens`、`cache_miss_tokens`、`tools` |
| `tool` | 每次工具调用 | 输入 `tool_name`、`caller`；输出 `result_summary`（500 字符）；metadata：`status`（ok/error） |

### JSONL 字段

每行一个 span：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `trace_id` / `span_id` / `parent_span_id` | string | Trace 与 span 标识 |
| `name` | string | `task` / `llm` / `tool` |
| `start_time` / `end_time` | float | Unix 秒 |
| `latency_ms` | float | 结束时间减开始时间 |
| `input` / `output` / `metadata` | object | 见上表 |

## 漂移检测

`observability.DriftDetector` 实现五类漂移信号，阈值固定：

| 信号 | 检测逻辑 | 严重度 |
| --- | --- | --- |
| `goal_drift` | 当前目标与原始目标的关键词 Jaccard 重叠低于 0.15（低于 0.05 为 critical） | warning / critical |
| `repeated_steps` | 连续 3 次相同工具调用，或单一工具占比过高 | warning |
| `subtask_overrun` | 已用步骤超过 `MaxSteps` 的 50% | warning |
| `goal_rewrite` | 目标被改写且与原始目标重叠低于 0.3 | warning |
| `unused_evidence` | 工具结果含异常信号但后续步骤未引用 | warning |

`DriftDetector` 是独立组件，通过 `NewDriftDetector(goal, maxSteps)`、`RecordStep`、`Check` 驱动，产出 `DriftReport`；默认 agent 循环当前未自动调用它，因此不会自动注入纠偏提示。

## 成本与统计

`observability.ComputeStats(tracesDir, days)` 扫描 JSONL 并聚合；`GET /api/stats` 与 `nexus stats` 各自实现了相近的聚合。

| 指标 | 说明 |
| --- | --- |
| 任务数 / 成功数 / 成功率 | `task` span 计数，`metadata.status != "error"` 视为成功 |
| 输入 / 输出 Token | 所有 `llm` span 累加 |
| 成本（CNY） | 统一按输入 ¥10 / 百万 token、输出 ¥30 / 百万 token 计算，不区分模型 |
| 平均 / P95 / P99 / 最大延迟 | 基于 `task` span 的 `latency_ms` |
| 工具调用数 / 失败率 | `tool` span 计数，`status=error` 计入失败 |
| Prompt cache 命中率 | `cache_hit_tokens / (cache_hit_tokens + cache_miss_tokens)` |
| 按模型 | `by_model` 聚合 Token 与成本；`GET /api/stats` 另返回按日期的 `by_date` |

`config.yaml` 中存在 `budget_simple_max_tokens`、`budget_complex_max_tokens`、`budget_high_value_max_tokens`、`budget_exceed_strategy` 字段；当前运行时未用它们设置 `Run.TokenBudget`，预算提醒来自运行上下文中的 `TokenBudget`。

## 告警系统

`observability.AlertManager` 提供规则接口 `AlertRule.Check(metrics)`、通道接口 `AlertChannel.Send(alert)`、以及 `Evaluate` / `Emit` / `History` / `GetHistory`。

### 内置规则（`SetupDefaultAlerts`）

| 规则 | 触发条件 | 严重度 |
| --- | --- | --- |
| `CostExceedRule` | `total_cost_cny` 超过 10 | warning |
| `ToolFailureSpikeRule` | 工具失败率超过 30%，且调用数 ≥ 5 | warning |
| `TaskSuccessRateRule` | 任务成功率低于 70%，且任务数 ≥ 3 | critical |
| `DriftCriticalRule` | `drift_critical_count` > 0 | critical |

### 通道与存储

| 通道 | 说明 |
| --- | --- |
| `ConsoleAlertChannel` | 打印到标准输出 |
| `LogAlertChannel` | 追加 JSONL 到构造时指定的目录 |

`GET /api/alerts` 与 `nexus alerts` 读取 `~/.agentnexus/alerts/alerts_{date}.jsonl`。默认运行时未自动创建并装配 `AlertManager`，需要调用方显式 `SetupDefaultAlerts` 并定期 `Evaluate` 才会产生告警记录。

## 健康检查

`GET /health` 调用 `Runtime.Health()`，返回：

```json
{
  "status": "ok",
  "checks": {
    "llm": { "status": "ok", "model": "deepseek-v4-flash" },
    "memory": { "status": "ok", "memory_count": 42 },
    "traces_dir": { "status": "ok", "path": "~/.agentnexus/traces" },
    "disk_space": { "status": "ok", "free_gb": 120.5, "total_gb": 500.0, "used_pct": 45.2 },
    "mcp": { "status": "ok", "total": 3, "healthy": 3, "degraded": 0, "failed": 0 },
    "shell_sandbox": { "status": "ok", "backend": "bubblewrap" }
  },
  "uptime_seconds": 3600,
  "timestamp": 1760000000.0
}
```

未配置模型时 `llm` 为 `degraded`，整体状态降级，HTTP 返回 503。`GET /alive` 始终返回 200，用于存活探测。

## 审计日志

### 注册表审计

`tools.Registry` 对启用 `AuditEnabled` 的工具记录 `AuditEntry`：

| 字段 | 说明 |
| --- | --- |
| `tool_name` / `caller` | 工具与调用者 |
| `params` / `result_summary` | 会话审计隐藏参数和成功结果正文，显示 `[REDACTED]`。调用失败时结果为空 |
| `duration_ms` | 执行耗时 |
| `hitl_triggered` / `hitl_decision` | 是否触发人工确认及结果（`user_allowed` / `user_denied` / `no_channel` / `cancelled` / `timeout`） |
| `error` | 错误正文以 `[REDACTED]` 代替，无错误时为 `null` |
| `status` / `gate` | `ok`/`blocked`/`error` 与拦下或失败的关卡（`rbac`/`enabled`/`schema`/`rate_limit`/`hitl`/`timeout`/`panic`） |
| `risk_level` / `schema_validation` | 风险等级；`schema_validation` 仅表示参数校验（`passed`/`failed`/空串=未校验） |
| `timestamp` | Unix 秒 |

### 读取路径

| 入口 | 来源 |
| --- | --- |
| TUI `/audit` | 当前会话最近 20 条，最新在前 |
| `GET /api/audit?session_id=…` | 指定会话最近的工具审计，按完成顺序返回 |
| `nexus audit` | 扫描 `tool` span，按开始时间倒序显示工具、调用者、结果摘要、耗时 |

每个已加载的会话在内存中保留最近 256 条记录，主代理和所属子代理共用这份历史。只记录到达注册表且启用审计的调用。重启后不会从 Trace 或数据库回填。Trace 独立存储，仍可能包含工具输出。

`session_id` 必填，缺失或重复返回 400，未加载的会话返回 404。`tool` 按名称精确匹配，筛选后取最近 `limit` 条，默认 50，范围 1 到 100。响应包含 `session_id`、`entries` 和本次返回的 `count`。空列表为 `[]`。

## 观测入口

### CLI 命令

```bash
nexus stats --days 7           # Token 成本统计
nexus audit --limit 20         # 工具审计（基于 Trace tool span）
nexus logs list --days 7       # Trace 列表
nexus logs view --trace-id X   # Trace span 树
nexus health                   # 健康检查
nexus alerts --days 7          # 告警历史
```

### API 端点

| 端点 | 说明 |
| --- | --- |
| `GET /health` | 健康检查（readiness probe） |
| `GET /alive` | 存活探测 |
| `GET /api/stats?days=7` | Token 与任务统计 |
| `GET /api/logs?days=7` | Trace 列表（最近 50 个） |
| `GET /api/logs/{traceID}` | Trace 详情 |
| `GET /api/audit?session_id=…&limit=50&tool=` | 会话审计快照 |
| `GET /api/alerts?days=7&severity=` | 告警历史 |
| `GET /api/alerts/rules` | 告警规则列表 |
| `GET /api/runtime/status` | 运行时状态 |

### 桌面端 GUI

| 页面 | 路由 | 功能 |
| --- | --- | --- |
| Stats | `/settings/stats` | 统计卡片 + Token 图表 + Trace 详情 |
| Health | `/settings/health` | 健康检查仪表盘（6 项子系统） |
| Alerts | `/settings/alerts` | 告警历史 + 规则列表 |
| Audit | `/settings/audit` | 审计日志查看器 |
| Timeline | `/chat/{sessionId}/timeline` | 会话级时间线：每步动作与模型上下文 |
| StatusBar | 底部常驻 | 连接状态、上下文窗口、Token I/O |
| MCP | `/settings/mcp` | MCP 服务器健康仪表盘 |

## 会话时间线（Session Timeline）

桌面时间线按运行和步骤展示工具调用、技能、耗时与模型上下文。瀑布图按累计模型耗时或流式输出字符数绘制，横条长度表示单步用量，工具耗时单列。旧记录缺少两项度量时显示事件时间戳。点击步骤可检查事件、结果和上下文。展开调用关系可查看单次工具、技能和子代理入口。

`view=timeline` 把同一运行、同一步骤的连续流式片段合并成 `token_summary`。分页应使用 `last_id` 和 `has_more`。执行详情保留工具事件，`view=raw` 可逐条查看原始流式片段。`agent_id` 默认为 `main`，查看子代理事件和快照时传入对应的子代理 ID。

### 事件词汇

| 事件 | 内容 |
| --- | --- |
| `tool_start` / `tool_done` | 工具调用与结果：`name`、`arguments`、`result`、`id`、`duration_ms`、`risk_level`、`error` |
| `skill_recommended` / `skill_auto_selected` / `skill_loaded` | 技能推荐、注入、按需加载 |
| `turn_journal` | `LLM_CALL` 模型统计和 `ANSWER_VETOED` 的原因 |
| `run_finished` | 运行状态、用量和未完成原因 |
| `thinking` | 模型思考文本 |
| `token` / `reasoning` | 流式答案与推理片段 |
| `run_recovery` | 运行恢复记录：状态、答案、错误、持久化结果、失败建议 |

### 数据链路

```text
agent.Agent (OnEvent)
  ├─ 模型调用前 → ContextRecorder(step, messages) → context_snapshots
  └─ 事件 → Session.RunTurn 的 persist/emit
       ├─ RunJournal → session_events
       └─ emit：WebSocket 推送
```

- 存储：`memory.db` 的 `session_events`（追加式，自增 `id` 游标）与 `context_snapshots`（按 run/step 全量 messages JSON）。
- 主代理的运行日志会批量写入，写入失败时恢复记录携带 `timeline_error`。
- 事件键为 `(session_id, run_id, seq)`。模型统计单独保存，不参与 WebSocket 事件重放。

### API

| 端点 | 说明 |
| --- | --- |
| `GET /api/session/{sid}/events?after={id}&limit=2000` | 事件日志增量拉取 |
| `GET /api/session/{sid}/context/{runID}/{stepID}` | 该步模型调用前的完整上下文 |
| `GET /api/session/{sid}/context-steps/{runID}` | 有快照的 step 列表 |

### 典型排查流程

```text
1. nexus stats → 发现任务成功率下降
2. nexus logs list → 找到失败的 trace_id
3. nexus logs view --trace-id X → 查看 span 树，定位出错步骤
4. 检查 tool span 的 metadata.status == "error"
5. nexus audit → 查看工具调用与 HITL 结果
6. nexus alerts → 检查是否有相关告警
7. nexus health → 确认各子系统状态
```