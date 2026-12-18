# TUI 功能命令

运行 `nexus tui` 启动终端界面；`nexus --continue` 继续当前目录最近的会话。stdin 不是交互终端时退回逐行模式。

## 界面与按键

Bubble Tea 界面使用备用屏幕。宽度达到 110 列时右侧显示 30 列信息栏（会话、模型、上下文、活动、todo、子代理、附件、技能）；低于 110 列时只保留单栏对话。Header 在空间足够时显示模型、工作区、计划模式、思考强度与上下文占用，Footer 显示运行状态和操作提示。

| 按键 | 操作 |
| --- | --- |
| Enter | 发送当前输入 |
| Ctrl+C、Ctrl+Q | 空闲时退出；运行中先请求取消当前任务 |
| Ctrl+N | 新建会话 |
| Ctrl+P | 切换计划模式 |
| Ctrl+E | 循环思考强度 `none → low → medium → high` |
| Ctrl+L | 清空当前显示 |
| PgUp、PgDn | 向上/向下滚动 8 行 |
| Home、End | 跳到记录顶部/底部 |
| Esc | 关闭帮助；确认弹窗中表示拒绝 |
| y、n | 确认弹窗中批准/拒绝 |
| Backspace、字符键、空格 | 编辑输入 |

输入 `/` 时显示最多 6 条命令候选。`/help` 打开命令与键位帮助，`Esc` 关闭。工具需要人工确认时显示摘要弹窗，`y` 批准，`n` 或 `Esc` 拒绝。

## 会话与执行

| 命令 | 操作 |
| --- | --- |
| `/help` | 打开或关闭命令帮助 |
| `/status` | 显示计划模式、技能、步数与输入/输出 token |
| `/clear` | 清空显示与对话上下文 |
| `/session` | 显示当前会话 ID 与工作区 |
| `/plan on\|off` | 设置计划模式；不带参数时报告当前状态 |
| `/effort [default\|none\|low\|medium\|high]` | 查看或设置思考强度，`default` 清除显式设置 |
| `/think default\|none\|low\|medium\|high` | 同 `/effort`；`default` 清除显式设置 |
| `/stop` | 请求取消当前任务 |
| `/todo` | 查看任务清单 |
| `/undo`、`/redo`、`/reset` | 撤销/重做检查点、清空会话历史 |
| `/compact [instructions]` | 压缩会话记忆，返回节省的 token 数 |
| `/new` | 新建会话 |
| `/sessions` | 列出当前工作区最近 10 个会话 |
| `/resume <id>` | 恢复当前工作区中的会话 |
| `/quit`、`/exit` | 退出 |

`/resume` 只接受属于当前工作区的会话。`/plan` 和 `/effort` 参数错误时保留原设置。`/subagents send` 和 `/subagents cancel` 仅操作当前会话的子代理。确认请求期间其他按键不会修改输入。

## 子代理与时间线

```text
/subagents
/subagents list
/subagents cancel <subagent_id>
/subagents send <subagent_id> <text>
/timeline
/context <run_id> <step_id>
```

`/subagents` 默认列出当前会话的子代理 ID、状态与任务。`/timeline` 读取最近 50 条会话事件。`/context` 读取指定 run 与 step 的上下文快照。

## 恢复

```text
/recover
/recover status
/recover retry
/recover save
```

`status` 显示当前恢复信息；`retry` 与 `save` 调用会话的 `RetrySave`。恢复只处理结果保存，不会重新执行已完成的工具调用。

## 记忆

```text
/memory
/memory list
/memory short
/memory read on|off
/memory write on|off
/memory delete <id>
/memory clear
/memory reflect [days]
```

交互界面和逐行模式共用这些命令。终端在本地解析 `/memory`，参数错误会显示用法。

- `/memory` 和 `/memory list` 列出最近 10 条长期记忆，`short` 显示当前会话的短期消息。
- `read off` 和 `write off` 分别暂停当前会话的自动读取和写入。用 `on` 恢复。开关不影响手动管理和对话保存。
- `reflect` 默认分析当前工作区最近 30 天的笔记。读写都开启且至少有 5 条符合条件的笔记时，才会请求模型分析。
- `delete` 按 ID 删除记录。`clear` 会清空所有工作区的长期记录、偏好和提案，保留对话和项目文件。

## 运行观测与评估

```text
/stats [days]
/logs
/trace <trace_id>
/health
/alerts [days]
/audit
/settings
/model
/providers
/persona
/plugin
/eval
/eval tasks
/eval suites
/eval run <suite>
```

- `/stats` 默认统计最近 7 天，显示任务数、成功率、token 与工具调用数。
- `/logs` 显示最近 1 天最多 20 条 span；`/trace` 按 Trace ID 列出 span 名称。
- `/audit` 显示最近 20 条工具审计记录。
- `/settings` 显示模型、Base URL 与最大步数；`/providers` 列出配置的 LLM 提供商；`/persona` 输出 persona 配置。
- `/plugin` 汇总技能、钩子与 MCP 发现数量。
- `/eval` 默认列出最多 20 个任务；`suites` 列出套件；`run <suite>` 运行评估套件。

## 附件与草稿

```text
/attach
/attach add <path>
/attach remove <index>
/attach clear

/draft
/draft load <path>
/draft clear
/draft send
```

附件随下一条消息发送，路径可加引号；单个附件上限 5 MB。`/draft` 默认显示当前草稿，`load` 读取 UTF-8 文件，`send` 把草稿移入输入区等待 Enter 发送，`clear` 清空草稿。

## 技能

```text
/skills
/skill <id>
```

`/skills` 列出发现的技能及显示名称；`/skill` 将选中技能的上下文写入当前会话的 Agent。

## 逐行模式

stdin 不是字符设备时，`nexus tui` 使用 `runLineTUI`。该模式只支持以下命令：

```text
/help
/session
/status
/config
/sessions
/new
/resume <id>
/history [N]
/audit
/clear
/plan [on|off]
/skills
/skill <id>
/todos
/todo
/memory
/effort [level]
/think [level]
/exit
/quit
```

`/audit` 显示当前会话最近 20 条工具记录。仅交互界面支持的命令会在本地提示不可用。工具确认以 `确认执行? [y/N]` 读取下一行。