# 🪝 Hooks 钩子系统

AgentNexus 的确定性规则层：在 agent 生命周期的固定挂点执行用户声明的命令。Go 运行时只实现**命令钩子**，没有进程内钩子、装饰器回调或插件回调。

## 命令钩子

```yaml
# config.yaml 的 hooks: 段（托管层，默认信任）
# ${AGENTNEXUS_HOME}/hooks.yaml（用户级，默认信任）
# <workspace>/.agentnexus 目录下的 hooks.yaml（项目级，需要指纹信任）
hooks:
  - event: before_tool_call
    matcher: "file_write|shell_exec"    # 可选正则，作用于 payload["name"]
    command: "./scripts/protect.sh"
    timeout: 30                         # 秒，默认 10，最大 600
    async: false                        # 当前始终同步执行
    enabled: true
    on_failure: warn                    # warn | block（仅拦截类事件允许 block）
```

来源按 `config.yaml` → `${AGENTNEXUS_HOME}/hooks.yaml` → `<workspace>/.agentnexus` 下的 `hooks.yaml` 顺序发现，匹配的钩子全部执行；某个钩子阻断后停止后续钩子。

`matcher` 只检查 `payload["name"]`，适用于工具类事件。正则无效时该钩子被跳过。

## 执行契约

- 子进程：Unix 用 `sh -c`，Windows 用 `cmd /c`，工作目录为 workspace
- **stdin**：JSON `{"hook_event", "session_id", "workspace", "payload", "abort_supported"}`
- **exit 0**：成功；stdout 若是 JSON，可带 `{"payload": {...}, "context": "文本"}`
- **exit 2**：记录为 `blocked`；只有拦截类事件（`before_*`、`user_prompt_submit`、`agent_stop`、`permission_request`）会实际阻断；stderr 作为阻断原因
- **其他非零 / 超时 / 启动失败**：记录为 `error` 或 `timeout`，不阻断

`payload` 中返回的字段会合并进 `Result.Payload`。当前 agent 只在 `before_tool_call` 消费 `payload["arguments"]` 覆盖工具参数；`context` 会被解析到 `Result.Context`，但现有调用点未把它注入模型上下文。

`on_failure` 参与配置校验（`block` 只能用于拦截类事件），但运行时的阻断只看拦截类事件的 exit 2。

### 环境隔离

钩子只继承白名单环境变量：`PATH`、`HOME`、`USERPROFILE`、`TEMP`、`TMP`、`SYSTEMROOT`、`COMSPEC`、`LANG`、`LC_ALL`、`APPDATA`、`LOCALAPPDATA`，以及所有 `AGENTNEXUS_*`。LLM API Key 等其他变量不会传递。

### 超时

每个钩子独立限时，`timeout` 默认 10 秒，最大 600 秒。超时在 Windows 上用 `taskkill /F /T` 结束进程树，Unix 上杀死子进程。

## 事件

配置校验接受以下事件。**当前 Go agent 实际触发的只有 7 个**：

| 事件 | payload 键 | 阻断效果 |
| --- | --- | --- |
| `user_prompt_submit` | `question`, `session_id` | 阻断则不启动本轮 run |
| `agent_start` | `question`, `session_id` | 忽略阻断结果 |
| `agent_stop` | `answer`, `session_id` | 提交答案前执行。阻断时要求模型修正，最多驳回两次。仍被拦截时标记 `blocked` 并替换被拒绝的正文。 |
| `agent_end` | `answer`, `steps`, `agent_id`, `session_id` | 忽略阻断结果 |
| `before_tool_call` | `name`, `arguments`, `session_id` | 阻断则该工具不执行；可用 `payload.arguments` 改写参数 |
| `after_tool_call` | `name`, `arguments`, `result`, `session_id`, `error` | 仅观测 |
| `on_tool_error` | `name`, `arguments`, `result`, `session_id`, `error` | 仅观测 |

以下事件可通过配置校验，但当前没有触发点：

`permission_request`、`notification`、`before_model_call`、`after_model_call`、`before_memory_op`、`after_memory_op`、`before_llm_call`、`after_llm_call`、`before_ltm_save`、`after_ltm_save`、`before_ltm_search`、`after_ltm_search`、`before_shell_exec`、`after_shell_exec`、`before_registry_invoke`、`after_registry_invoke`、`before_mcp_connect`、`after_mcp_connect`、`before_mcp_call_tool`、`after_mcp_call_tool`、`before_subagent_run`、`after_subagent_run`、`before_rag_search`、`after_rag_search`、`before_kb_ingest`、`after_kb_ingest`、`before_checkpoint`、`after_checkpoint`、`before_plugin_load`、`after_plugin_load`、`before_app_build`、`after_app_build`、`before_compact`、`after_compact`、`before_workflow_step`、`after_workflow_step`、`before_eval_run`、`after_eval_run`。

## 信任

项目级钩子按 `sha256(源文件路径 + event + command)` 生成指纹，存入 `${AGENTNEXUS_HOME}/hook_trust.json`（`{"trusted": ["..."]}`）。未信任的项目钩子不会执行，但在 `nexus hooks list` 和 `GET /api/hooks` 中可见。

- `nexus hooks trust approve <fingerprint>`
- `nexus hooks trust revoke <fingerprint>`
- `POST /api/hooks/trust {"fingerprint": "...", "action": "approve" | "revoke"}`
- `hook_trust: bypass` 跳过项目钩子的信任检查

`config.yaml` 与用户级 `hooks.yaml` 中的钩子默认信任。

## 日志

`hooks_journal: true` 时，每次钩子执行结果追加到 `${TRACES_DIR}/hooks.jsonl`：

```json
{"event":"before_tool_call","hook":"...","kind":"command","outcome":"ok","duration_ms":12,"exit_code":0,"stderr":"","timestamp":"...","ts":...}
```

`outcome` 为 `ok`、`blocked`、`error` 或 `timeout`。内存中保留最近 200 条；`nexus hooks journal` 和 `GET /api/hooks` 返回最近 50 条。

## 管理入口

```text
nexus hooks list
nexus hooks trust approve FINGERPRINT
nexus hooks trust revoke FINGERPRINT
nexus hooks journal
```

```text
GET  /api/hooks
POST /api/hooks/trust
```

`hooks_enabled: false` 时不发现任何钩子。`hook_schema_check` 与 `plugins_allow_code` 目前是保留配置，没有对应的运行时检查或代码加载器。
