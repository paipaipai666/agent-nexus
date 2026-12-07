> **[中文](CLI-TUI-Detailed.md) | [English](CLI-TUI-Detailed.en.md)**

# 🖥 CLI 与 TUI 模块（详细版）

## 概述

- **CLI** 使用 **Cobra**，入口命令为 `nexus`，命令树定义在 `go/internal/cli/root.go` 与同目录各命令文件。完整命令与参数见 [命令参考](Commands.md)。
- **TUI** 使用 **Bubble Tea** 与 **Lip Gloss**，实现位于 `go/internal/cli/tui.go`、`tui_bubble.go`、`tui_ui.go`、`tui_commands.go`。交互终端启动全屏 TUI；stdin 不是终端时退回逐行模式。

## CLI 命令结构

命令树由 Cobra 组合：10 个直接命令、8 个子命令组，以及内置的 `completion` 与 `help`。

```
nexus
├── init / config / version
├── sessions [-n N] [-r ID]
├── tui
├── --continue[=<session_id>]
├── serve [--host H] [--port N] [--no-auth]
├── stats [-d N]
├── audit [-n N] [-t TOOL]
├── health
├── alerts [-d N] [-s SEVERITY]
├── completion bash|zsh|fish|powershell
├── kb        add | list | search | reconcile | prepare
├── wiki      init | ingest | query | lint | stats | backfill | full-check | calibrate | review
├── memory    list | clear | project | pending | approve | reject | stats | reflect
├── logs      list | view
├── skill     list | get | validate | use | reset | status | init
├── hooks     list | journal | trust approve|revoke
├── mcp       status | tools | resources | prompts | retry | reload | enable | disable
└── eval      tasks | validate | run | suites | suite-run | compare | reports | stats | rag |
              agent | ci | trajectory | transcript | tool-selection | coherence | memory |
              component | code-bench | humaneval | swe-bench | fine-grained |
              memory-bench | hallucination | calibrate | fg | task | suite | baseline | benchmark
```

`eval` 同时保留扁平入口（如 `eval baseline save`、`eval suite-run`）和嵌套入口（如 `eval suite baseline save`），两者调用同一套 `EvalService`。

## TUI 架构

### 布局

```
┌──────────────────────────────────────────────────────────┐
│ Header: AgentNexus · model · workspace · PLAN/effort/ctx  │
├─────────────────────────────────────────┬────────────────┤
│                                         │  Sidebar       │
│  Transcript                             │  Session       │
│  (user / assistant / tool / result /    │  Model         │
│   thinking / error)                     │  Context       │
│                                         │  Activity      │
│                                         │  todo/subagent │
├─────────────────────────────────────────┴────────────────┤
│ Composer: ❯ input                                         │
│           操作提示                                        │
├──────────────────────────────────────────────────────────┤
│ Footer: 运行状态（Ready / Thinking / 动作） · 快捷键提示   │
└──────────────────────────────────────────────────────────┘
```

宽度阈值在 `View()` 中处理：

- 终端宽度 `>= 110` 列时，右侧显示 30 列信息栏，主区域相应收窄
- 宽度 `< 110` 列进入单栏模式，信息栏隐藏
- 宽度 `< 60` 列时 Footer 提示压缩；`< 58` 列时帮助条目改为两行紧凑格式
- 宽度小于 40 列按 40 列渲染，高度小于 10 行按 10 行渲染

### 渲染组件

| 组件 | 文件 | 说明 |
|------|------|------|
| `bubbleModel` | `go/internal/cli/tui_bubble.go` | Bubble Tea 模型，处理键位、会话、事件与确认 |
| `View` / 布局 | `go/internal/cli/tui_ui.go` | Header、Transcript、Composer、Footer、Sidebar、帮助与确认弹窗 |
| 斜杠命令 | `go/internal/cli/tui_bubble.go`、`tui_commands.go` | 基础命令与扩展命令实现 |
| 逐行模式 | `go/internal/cli/tui.go` | 非交互终端下的简化 REPL |

事件通过 channel 从 Agent 回传到 Bubble Tea：`token`、`tool_call`、`tool_result`、`thinking`/`reasoning`、`confirm_request`、`answer`、`error`、`turn_done`。

### 键位

| 按键 | 操作 |
|------|------|
| `Enter` | 发送当前输入 |
| `Ctrl+C` / `Ctrl+Q` | 空闲时退出；运行中先请求取消当前任务 |
| `Ctrl+N` | 新建会话 |
| `Ctrl+P` | 切换计划模式 |
| `Ctrl+E` | 循环思考强度 `none → low → medium → high` |
| `Ctrl+L` | 清空当前显示 |
| `PgUp` / `PgDn` | 向上/向下滚动 8 行 |
| `Home` / `End` | 跳到记录顶部/底部 |
| `Esc` | 关闭帮助；确认弹窗中表示拒绝 |
| `y` / `n` | 确认弹窗中批准 / 拒绝 |
| `Backspace`、字符键、空格 | 编辑输入 |

帮助界面可以通过输入 `/help` 或再次按 `Esc` 关闭。输入 `/` 时会显示最多 6 条命令候选。

### 确认流程

需要 HITL 的工具会触发 `confirm_request`。TUI 显示摘要弹窗，用户按 `y` 批准，按 `n` 或 `Esc` 拒绝；结果通过 `Runtime.ResolveConfirmation` 返回给等待中的工具调用。

### 内置斜杠命令

| 命令 | 说明 |
|------|------|
| `/help` | 打开或关闭命令与键位帮助 |
| `/status` | 会话、计划模式、技能、步数与 token 状态 |
| `/clear` | 清空显示和对话上下文 |
| `/session` | 显示会话 ID 与工作区 |
| `/plan on\|off` | 设置计划模式 |
| `/effort none\|low\|medium\|high`、`/think ...` | 设置思考强度；`default` 恢复默认 |
| `/stop` | 取消正在运行的任务 |
| `/todo` | 查看任务清单 |
| `/subagents [list\|cancel ID\|send ID TEXT]` | 查看或管理子代理 |
| `/timeline` | 最近会话事件 |
| `/context RUN_ID STEP_ID` | 查看上下文快照 |
| `/recover [status\|retry\|save]` | 恢复状态与重试保存 |
| `/undo` / `/redo` / `/reset` | 检查点操作 |
| `/compact [instructions]` | 压缩会话记忆 |
| `/new` / `/sessions` / `/resume ID` | 新建、列出、恢复会话 |
| `/skills` / `/skill ID` | 列出或选择技能 |
| `/memory [list\|search\|short\|delete\|clear\|reflect]` | 记忆管理 |
| `/kb [list\|search\|ingest]` | 知识库操作 |
| `/wiki [list\|stats\|query\|lint\|reviews\|text]` | Wiki 操作 |
| `/stats [days]` / `/logs` / `/trace ID` | 运行统计与 Trace |
| `/health` / `/alerts [days]` / `/audit` | 健康检查、告警与审计 |
| `/settings` / `/model` / `/providers` / `/persona` | 配置摘要与模型信息 |
| `/plugin` | 技能、钩子与 MCP 发现情况 |
| `/eval [tasks\|suites\|run SUITE]` | 评估入口 |
| `/attach [list\|add PATH\|remove INDEX\|clear]` | 附件 |
| `/draft [show\|load PATH\|clear\|send]` | 草稿 |
| `/quit`、`/exit` | 退出 |

详见 [TUI 功能命令](tui-commands.md)。

### 逐行模式

当 stdin 不是字符设备时，`nexus tui` 使用 `runLineTUI`，提供较小的命令集：`/help`、`/session`、`/status`、`/config`、`/sessions`、`/new`、`/resume ID`、`/history [N]`、`/search TEXT`、`/clear`、`/plan on|off`、`/skills`、`/skill ID`、`/todos`、`/memory`、`/effort LEVEL`、`/exit`、`/quit`。工具确认以 `[y/N]` 提示读取下一行。

## 设计模式

| 模式 | 应用 |
|------|------|
| **Cobra 命令树** | 每个领域一个 `newXxxCommand()`，统一通过 `RunE` 返回错误 |
| **Bubble Tea Elm 架构** | `Update` 处理键位与事件，`View` 纯渲染，`Init` 订阅事件 channel |
| **Lip Gloss 样式** | `AdaptiveColor` 适配深浅终端，颜色集中在 `tui_ui.go` |
| **事件通道** | Agent 回调写入带缓冲 channel，避免阻塞推理循环 |
| **共享运行时** | CLI、TUI、桌面端共用 `app.Runtime`、会话、记忆与评估服务 |