> **[中文](Commands.md) | [English](Commands.en.md)**

# ⌨ 命令参考

Cobra 命令树包含 20 个顶层命令：10 个直接命令、8 个子命令组，以及内置的 `completion` 与 `help`。以下命令与参数均取自 `go/internal/cli`。

## 全局行为

- 自动加载 `~/.agentnexus/config.yaml`；仅在文件中未显式设置某项时，才应用 `AGENTNEXUS_<KEY>` 环境变量
- 错误输出到 stderr，退出码 0/1；`--continue` 参数错误时返回 2
- 没有全局 `-n` 跳过确认的开关。需要 HITL 的工具在没有确认通道时会被阻断；`nexus tui` 与 `nexus serve` 提供确认通道

## 顶层命令

| 命令 | 说明 |
|------|------|
| `nexus init` | 首次交互式初始化（LLM API Key / Model / Base URL，均必填） |
| `nexus config [key] [value]` | 查看或设置配置，可用 `-s/--set <key> -v/--value <val>` |
| `nexus version` | 显示版本 |
| `nexus sessions [-n N] [-r ID]` | 列出最近会话，或按 ID 恢复 |
| `nexus tui` | 启动终端聊天界面 |
| `nexus --continue[=<session_id>]` | 恢复当前目录最近或指定的 TUI 会话 |
| `nexus serve [--host H] [--port N] [--no-auth]` | 启动 HTTP/WebSocket API 服务，默认 `127.0.0.1:18765`；`--no-auth` 关闭 WebSocket token 校验 |
| `nexus serve --desktop --port 0 --exit-on-stdin-close` | 供桌面宿主调用。系统分配端口，除 `/alive` 外的 HTTP 请求需 Bearer 令牌，WebSocket 使用 `api_key`，父进程关闭输入管道后退出。禁止与 `--no-auth` 合用 |
| `nexus stats [-d N]` | Token 成本统计，默认最近 7 天 |
| `nexus audit [-n N] [-t TOOL]` | 工具审计日志，默认 20 条 |
| `nexus health` | 系统健康检查（LLM/MCP/Memory/磁盘） |
| `nexus alerts [-d N] [-s SEVERITY]` | 告警历史，默认最近 7 天 |
| `nexus completion bash\|zsh\|fish\|powershell` | 生成 shell 补全脚本 |


## 记忆 `nexus memory`

| 命令 | 说明 |
|------|------|
| `memory list [--limit N]` | 查看长期记忆，默认 10 条 |
| `memory clear` | 清空长期记忆 |
| `memory project` | 显示当前项目的 `.agentnexus/` 项目记忆索引与状态 |
| `memory pending [--limit N]` | 列出待确认记忆提案，默认 20 条 |
| `memory approve <id>` | 批准一条待确认记忆 |
| `memory reject <id>` | 拒绝一条待确认记忆 |
| `memory stats` | 记忆库健康指标 |
| `memory reflect [-d N] [--max-memories N]` | 将近期笔记归纳为待确认提案 |

## 日志 `nexus logs`

| 命令 | 说明 |
|------|------|
| `logs list [-d N]` | 列出历史 Trace，默认最近 7 天 |
| `logs view [-t <trace_id>]` | 查看 Trace 的 Span 树 |

## 评估 `nexus eval`

直接命令：

| 命令 | 说明 |
|------|------|
| `eval tasks [--category C] [--difficulty D] [--type T]` | 列出评估任务 |
| `eval validate` | 验证数据集完整性 |
| `eval run <task_id> [--trials N]` | 运行单个任务 |
| `eval suites` | 列出评估套件 |
| `eval suite-run <name> [--trials N] [--concurrency N]` | 运行套件，默认并发 4 |
| `eval compare <suite>` | 运行套件并与 baseline 对比 |
| `eval reports` | 列出评估报告 |
| `eval stats` | 评估系统统计 |
| `eval agent [-d N] [--json]` | 单 Agent 执行质量 |
| `eval ci [-d N]` | CI 模式，失败时退出码 1 |
| `eval trajectory [-d N] [-t <trace_id>]` | 轨迹质量（确定性规则） |
| `eval tool-selection [-d N]` | 工具选择与调用质量 |
| `eval coherence [-d N]` | 回答连贯性与完成度 |
| `eval component [-d N]` | 组件级评估（Coder/Researcher/Executor/Analyst） |
| `eval hallucination [-d N] [-t <trace_id>] [--json]` | 无依据断言检测 |
| `eval memory` | 长期记忆健康指标 |
| `eval code-bench [-n N] [-j N]` | coding 评估套件，默认并发 2 |
| `eval humaneval [-D <dataset>] [-t <trace_id>]` | HumanEval 代码生成 |
| `eval swe-bench [-D <dataset>]` | SWE-bench issue 修复 |
| `eval fine-grained [-s <suite>] [-n N] [-j N]` | 逐任务、逐 grader 结果，默认 suite `coding` |
| `eval fg [--judge] [--json <path>] [-s <scope>]` | 按模块输出质量、成本与性能指标 |

子命令组：

| 命令 | 说明 |
|------|------|
| `eval task list [-c C] [-d D] [-t T] [--json]` | 列出任务 |
| `eval task show <task_id>` | 任务详情 |
| `eval task validate` | 验证数据集 |
| `eval task run <task_id> [-n N]` | 运行单个任务 |
| `eval suite list` | 列出套件 |
| `eval suite show <name>` | 套件详情 |
| `eval suite run <name> [--ci] [-n N] [-j N]` | 运行套件，`--ci` 失败时退出码 1 |
| `eval suite baseline list` | 列出 baseline |
| `eval suite baseline save <name>` | 运行套件并保存 baseline |
| `eval suite baseline compare <name>` | 与 baseline 对比 |
| `eval baseline save <suite>` | 运行套件并保存 baseline |
| `eval baseline show <suite>` | 显示已保存的 baseline |
| `eval transcript list [-d N] [-n N] [-t TOOL] [-k KEYWORD] [--json]` | 列出 Trace 转录 |
| `eval transcript show <trace_id>` | 显示指定 Trace 的完整 span |
| `eval transcript failures [-d N] [-n N]` | 显示失败的 Trace |

## Skill `nexus skill`

| 命令 | 说明 |
|------|------|
| `skill list [-n <namespace>]` | 列出已安装的技能 |
| `skill get <id>` | 显示技能详情 |
| `skill validate [<id>]` | 校验技能定义 |
| `skill use <id>` | 设置默认技能 |
| `skill reset` | 清除默认技能 |
| `skill status` | 当前技能状态 |
| `skill init <id> [--name N] [--description D] [--workflow] [--force]` | 在 `~/.agentnexus/skills` 下创建模板 |

## Hooks `nexus hooks`

| 命令 | 说明 |
|------|------|
| `hooks list` | 列出发现的命令钩子 |
| `hooks journal` | 显示最近的钩子执行记录 |
| `hooks trust approve <fingerprint>` | 信任一个项目钩子 |
| `hooks trust revoke <fingerprint>` | 撤销项目钩子信任 |

## MCP `nexus mcp`

| 命令 | 说明 |
|------|------|
| `mcp status` | 显示 MCP 服务器状态 |
| `mcp tools [--server S]` | 列出 MCP 工具 |
| `mcp resources [--server S]` | 列出 MCP 资源 |
| `mcp prompts [--server S]` | 列出 MCP 提示 |
| `mcp retry [--server S]` | 重试失败的服务器 |
| `mcp reload [--server S]` | 重新加载服务器 |
| `mcp enable <server>` / `mcp disable <server>` | 启用或禁用服务器 |
