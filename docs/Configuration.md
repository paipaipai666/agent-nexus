> **[中文](Configuration.md) | [English](Configuration.en.md)**

# ⚙ 配置参考

## 加载顺序

```
内置默认值  <  环境变量（仅填充 YAML 未出现的顶层键）  <  config.yaml
```

环境变量只填充 YAML 中**未出现**的顶层键，因此 YAML 中显式写出的键不会被环境变量覆盖。`nexus config` 会为每项标注来源（`default` / `config.yaml` / `env`）。

- 配置文件：`${AGENTNEXUS_HOME}/config.yaml`，根目录默认 `~/.agentnexus`
- 数据根目录：`AGENTNEXUS_HOME`（默认 `~/.agentnexus`）
- 环境变量名：`AGENTNEXUS_` + 配置键大写，例如 `AGENTNEXUS_LLM_MODEL_ID`、`AGENTNEXUS_MCP_ENABLED`
- 只支持顶层键；不支持 `__` 嵌套索引。列表、映射和结构体值按 YAML 文本解析，例如 `AGENTNEXUS_HOOKS='[{event: agent_end, command: notify}]'`
- 旧式 `llm_model_id` / `llm_base_url` / `llm_api_key` 与 `llm_providers` 同时存在时，模型解析优先使用 `llm_providers`，旧字段作为回退

## 关键路径

下表中的 `${HOME}` 指数据根目录 `${AGENTNEXUS_HOME}`。

| 数据 | 默认路径 | 环境变量 |
|------|----------|----------|
| 配置文件 | `${HOME}/config.yaml` | — |
| 技能目录 | `${HOME}/skills/` | — |
| 用户钩子 | `${HOME}/hooks.yaml` | — |
| 项目钩子 | `<workspace>/.agentnexus` 目录中的 `hooks.yaml` | — |
| 钩子信任记录 | `${HOME}/hook_trust.json` | — |
| 向量存储 | `${HOME}/rag_catalog.db` 的 `go_vectors` 表 | — |
| 记忆数据库 | `${HOME}/memory.db` | `AGENTNEXUS_MEMORY_DB_PATH` |
| 追踪目录 | `${HOME}/traces/` | `AGENTNEXUS_TRACES_DIR` |
| 知识库目录数据库 | `${HOME}/rag_catalog.db` | `AGENTNEXUS_RAG_CATALOG_DB_PATH` |
| 钩子 journal | `${TRACES_DIR}/hooks.jsonl` | — |
| 模型能力缓存 | `${HOME}/capability-cache/` | — |

## LLM 与模型

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `llm_api_key` | — | 旧式单 provider 模式的 API Key |
| `llm_model_id` | — | 旧式单 provider 模式的模型 ID（可含 provider 前缀） |
| `llm_base_url` | — | 旧式单 provider 模式的 Base URL，必须以 `http://` 或 `https://` 开头 |
| `llm_timeout` | `60` | 请求超时（秒） |
| `model_tool_calling` | `null` | 覆盖模型的工具调用能力检测 |
| `model_json_mode` | `null` | 覆盖 JSON 模式能力检测 |
| `model_thinking` | `null` | 覆盖思考能力检测 |
| `model_thinking_effort` | `medium` | `none` / `low` / `medium` / `high` |
| `llm_providers` | `[]` | 多 provider 列表，见下表 |
| `active_provider` | `""` | 选中的 provider |
| `active_model` | `""` | 选中的模型，格式 `provider/model_id` |
| `judge_model` | `""` | 评审模型，格式 `provider/model_id`，优先于旧式 Judge 字段 |
| `judge_model_id` | `""` | 旧式评审模型 ID |
| `judge_api_key` | `""` | 旧式评审 Key；为空时回退到当前模型 Key |
| `judge_base_url` | `""` | 旧式评审 Base URL |

### `llm_providers[]`

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `name` | — | provider 名，用于 `active_model` 前缀 |
| `base_url` | — | 必须以 `http://` 或 `https://` 开头 |
| `api_key` | — | |
| `timeout` | `60` | 秒，必须大于 0 |
| `models` | `[]` | 每项含 `model_id` 与可选 `override` |
| `model_id` | `""` | 旧式单模型写法，转为 `models` 的一项 |

`models[].override` 可覆盖 `context_length`、`max_output_tokens`、`supports_vision`、`supports_tool_calling`、`supports_json_mode`、`supports_json_schema`、`supports_thinking`、`supports_parallel_tool_calls`、`input_price_cny_per_mtok`、`output_price_cny_per_mtok`。

评审模型解析顺序：`judge_model` → 旧式 Judge 字段（任一非空）→ 当前活动模型。

## Agent 与子代理

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `max_agent_steps` | `50` | 最大 ReAct 步数，范围 1–200 |
| `append_system_prompt` | `""` | 追加到系统上下文末尾的用户指令，不覆盖安全约束 |
| `subagent_max_concurrent` | `3` | 并发子代理上限，范围 1–8；运行时信号量使用此值 |
| `subagent_timeout_sec` | `1800` | 子代理超时（秒），必须大于 0 |
| `subagent_collaboration_enabled` | `true` | 为 `false` 时不注册 `subagent_start`/`subagent_wait`/`subagent_send` 及子代理 `report`/`ask` 工具，并拒绝向子代理发送消息；`subagent_run` 保持可用 |

## 记忆、上下文与压缩

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `memory_db_path` | `${HOME}/memory.db` | 为空时在收尾阶段填入默认路径 |
| `traces_dir` | `${HOME}/traces` | 同上 |
| `max_memories` | `1000` | 长期记忆上限，范围 100–100000 |
| `memory_ttl_days` | `90` | 过期天数，范围 7–365 |
| `memory_llm_gate` | `false` | 保存前是否经 LLM 判定 |
| `trace_retention_days` | `30` | 范围 1–365 |
| `transcript_enabled` | `true` | 会话原文归档 |
| `autocompact_buffer_tokens` | `8000` | 范围 1000–100000 |
| `memory_index_segment_size` | `20` | 范围 5–100 |
| `memory_index_max_tokens` | `4000` | 范围 500–100000 |
| `large_result_threshold` | `10240` | 大结果折叠阈值（字节），范围 1024–1048576 |
| `offload_enabled` | `true` | 大结果落盘 |
| `snip_enabled` | `true` | 历史片段裁剪 |
| `time_microcompact_interval` | `300` | 秒，范围 60–3600 |
| `post_compact_max_files` | `5` | 范围 1–100 |
| `post_compact_token_per_file` | `5000` | 范围 500–50000 |
| `post_compact_token_budget` | `50000` | 范围 1000–200000 |

## RAG 与嵌入

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `enable_contextual_retrieval` | `false` | 预留；当前 Go 摄取路径未消费 |
| `enable_query_rewrite` | `true` | 查询改写 |
| `enable_multi_query` | `true` | 多变体检索 |
| `enable_hyde` | `false` | HyDE |
| `hyde_question_only` | `true` | HyDE 仅生成问题 |
| `enable_context_expansion` | `true` | 预留；当前 Go 检索路径未消费 |
| `rag_multi_query_count` | `3` | 范围 1–5 |
| `rag_context_window` | `1` | 预留；范围 0–3 |
| `rag_context_max_chunks` | `6` | 预留；范围 1–12 |
| `embedding_model` | `BAAI/bge-small-zh-v1.5` | 本地嵌入模型 |
| `reranker_model` | `BAAI/bge-reranker-v2-m3` | 本地重排模型 |
| `chroma_persist_dir` | `${HOME}/chroma` | 兼容键；仅用于推导卸载/历史文件的父目录 |
| `rag_catalog_db_path` | `${HOME}/rag_catalog.db` | 知识库目录数据库 |
| `rag_default_namespace` | `default` | |
| `rag_collection_prefix` | `kb_` | |

## Wiki

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `wiki_enabled` | `false` | 与 `modules.wiki.enabled` 同步 |
| `wiki_namespace` | `wiki` | |
| `wiki_review_sla_p1_days` | `7` | 范围 1–90 |
| `wiki_review_sla_p2_days` | `14` | 范围 1–90 |
| `wiki_review_sla_p3_days` | `30` | 范围 1–180 |
| `wiki_propagation_max_depth` | `3` | 范围 1–10 |
| `wiki_calibration_retrigger_pct` | `0.5` | 范围 0.1–2.0 |
| `wiki_jaccard_direct_quote` | `0.6` | 范围 0–1 |
| `wiki_jaccard_paraphrase` | `0.4` | 范围 0–1 |
| `wiki_cosine_paraphrase` | `0.7` | 范围 0–1 |
| `wiki_cosine_source` | `0.35` | 范围 0–1 |
| `wiki_drift_threshold` | `0.5` | 范围 0–1 |

## Shell 与文件

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `shell_enabled` | `true` | |
| `shell_confirm` | `true` | 保留字段；HITL 由工具元数据 `RequireHITL` 控制 |
| `shell_timeout` | `30` | 秒，范围 1–300 |
| `shell_execution_backend` | `auto` | `auto` / `native` / `docker` / `disabled` / `local_unsafe` |
| `shell_execution_memory_mb` | `256` | 范围 64–8192 |
| `shell_execution_docker_image` | `python:3.11-slim` | Docker 后端镜像 |
| `file_read_max_mb` | `10.0` | 范围 1–100 |
| `allowed_paths` | `[]` | 工作区与 `${HOME}` 之外的额外允许根目录 |
| `shell_blacklist` | `[]` | 追加的正则黑名单；内置危险模式始终生效 |

## MCP

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `mcp_enabled` | `false` | 启动时是否连接 MCP 服务器 |
| `mcp_startup_timeout` | `15` | 声明并校验；当前连接超时由每个服务器的 `timeout_sec` 决定 |
| `mcp_servers` | `[]` | 服务器列表，见 [MCP 集成](MCP-Integration.md) |

### `mcp_servers[]`

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `name` | — | 必填，用于工具前缀与状态查询 |
| `enabled` | `true` | |
| `transport` | `stdio` | `stdio` / `streamable_http`；`http` 归一化为 `streamable_http` |
| `command` | `null` | stdio 必填 |
| `args` / `env` / `cwd` | `[]` / `{}` / `null` | stdio 启动参数 |
| `url` / `headers` | `null` / `{}` | streamable_http 必填 URL |
| `tool_prefix` | `null` | 工具名前缀，默认使用 `name` |
| `include_tools` / `exclude_tools` | `[]` | 按远端名或本地名过滤 |
| `import_tools` | `true` | 为 false 时不导入工具 |
| `import_resources` / `import_prompts` | `true` | 解析并保留；资源/提示桥接工具按实际发现结果注册 |
| `auto_context` | `true` | 把资源/提示摘要注入上下文 |
| `auto_context_max_items` | `20` | 范围 0–200 |
| `auto_context_max_chars` | `4000` | 范围 0–50000 |
| `health_check_interval_sec` | `30` | 声明并校验；当前没有后台健康检查循环 |
| `reconnect_initial_delay_sec` / `reconnect_max_delay_sec` | `1` / `60` | 声明并校验；重连由手动 retry/reload 触发 |
| `reconnect_max_attempts` | `0` | 声明并校验 |
| `max_concurrency_per_server` | `4` | 声明并校验 |
| `allowed_agents` | `[react_agent, subagent_explorer, subagent_executor]` | 工具 RBAC 白名单 |
| `risk_level` | `medium` | `low` / `medium` / `high` |
| `require_hitl` | `false` | 每次调用是否需人工确认 |
| `timeout_sec` | `60` | 连接与调用超时，范围 1–600 |
| `rate_limit_per_min` | `10` | 每个工具每分钟调用上限，0 表示不限 |

## 钩子

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `hooks` | `[]` | 内联命令钩子列表 |
| `hooks_enabled` | `true` | 关闭后不发现任何钩子 |
| `hook_trust` | `strict` | `strict` 校验项目钩子；`bypass` 放行 |
| `hitl_hooks_may_approve` | `false` | 保留字段；当前没有钩子批准路径 |
| `hook_schema_check` | `true` | 保留字段；事件白名单在配置校验阶段执行 |
| `hooks_journal` | `true` | 写入 `${TRACES_DIR}/hooks.jsonl` |
| `plugins_allow_code` | `false` | 保留字段；当前没有插件代码加载器 |

### `hooks[]`

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `event` | — | 必填，必须是受支持事件 |
| `command` | — | 必填，`sh -c`（Windows 为 `cmd /c`）执行 |
| `matcher` | `null` | 正则，作用于 `payload["name"]` |
| `timeout` | `10` | 秒，必须大于 0 且不超过 600 |
| `async` | `false` | 声明并对外展示；当前执行始终同步 |
| `enabled` | `true` | |
| `on_failure` | `warn` | `warn` / `block`；`block` 仅允许用于拦截类事件 |

## 技能与扩展

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `skills_default_namespace` | `default` | 无子目录时的技能命名空间 |
| `default_skill` | `""` | 默认技能，格式 `namespace/id` |
| `skill_auto_route` | `true` | 按用户输入自动选择技能 |
| `skill_auto_route_min_score` | `2.0` | 自动路由最低分，范围 0.1–100 |
| `skill_auto_route_margin` | `0.75` | 第一名与第二名的最小分差，范围 0–100 |
| `skill_auto_route_llm_fallback` | `true` | 声明并校验；当前 Go 路由没有 LLM 回退 |
| `skill_context_token_ratio` | `0.02` | 声明并校验，范围 0.001–0.2 |
| `skill_context_max_tokens` | `4000` | 声明并校验，范围 200–50000 |
| `extensions_enabled` | `true` | 由 `GET /api/config/extensions` 回报 |
| `extensions_dirs` | `[]` | 追加到技能发现根目录 |
| `plugins_auto_discover` | `true` | 保留字段；当前没有插件发现器 |

## 运行时与预算

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `runtime_profile` | `default` | 运行配置档位 |
| `budget_simple_max_tokens` | `5000` | 范围 1000–100000 |
| `budget_complex_max_tokens` | `50000` | 范围 5000–500000 |
| `budget_high_value_max_tokens` | `200000` | 范围 10000–2000000 |
| `budget_exceed_strategy` | `compress` | |

## 模块选择

```yaml
modules:
  agent:         { enabled: true }
  short_term:    { enabled: true }
  long_term:     { enabled: true }
  wiki:          { enabled: false }
  evaluation:    { enabled: true }
  observability: { enabled: true }
```

每项支持 `enabled` 和 `factory`。Go 运行时按固定组件装配，`factory` 仅被解析，没有工厂加载器。`modules.wiki.enabled` 与 `wiki_enabled` 双向同步：未显式写 `modules.wiki` 时取 `wiki_enabled`，否则以 `modules.wiki` 为准。详见 [运行时模块](Runtime-Modules.md)。

## Persona

```yaml
persona:
  agent_name: "Nexus"
  identity: "开发搭档"
  tone: "直接、简洁，不啰嗦"
  projects:
    - name: "AgentNexus"
      focus: "v0.2.0 发布"
```

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `persona.agent_name` | `""` | Agent 名称 |
| `persona.identity` | `""` | 角色定义 |
| `persona.tone` | `""` | 沟通风格 |
| `persona.projects` | `[]` | 每项含 `name`、`focus`；`focus` 为空时填 `进行中` |

也可在桌面端 Settings 页面编辑。

## 其他

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `tavily_api_key` | — | `web_search` / `web_fetch` 所需 |
| `enable_user_reaction` | `true` | 声明并校验；当前 `express_reaction` 始终注册 |
| `capabilities` | `{}` | 运行时能力状态；收尾时确保含 `states`、`skills`、`mcp_servers` 子映射 |

## 启动服务

`nexus serve` 启动桌面端使用的 HTTP/WebSocket API：

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `--host` | `127.0.0.1` | 监听地址 |
| `--port` | `18765` | 监听端口 |
| `--no-auth` | 关闭 | 不生成 WebSocket 鉴权令牌 |

就绪行输出 JSON：`{"status":"ready","port":18765,"auth_token":...}`；除 `--no-auth` 外会生成随机令牌。