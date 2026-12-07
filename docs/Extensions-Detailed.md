# 🧩 Extensions 扩展模块（详细版）

## 现状

Go 运行时**没有**扩展/插件加载器：没有扩展管理器，也没有发现、加载或卸载流程，更不会执行插件代码。`extensions_*` 和 `plugins_*` 配置目前只有下面列出的实际用途。

| 配置 | 实际用途 |
| --- | --- |
| `extensions_enabled` | 由 `GET /api/config/extensions` 原样回报 |
| `extensions_dirs` | 追加到技能发现根目录，用于发现 `SKILL.md` 与 `workflow.yaml` |
| `plugins_auto_discover` | 解析，无消费方 |
| `plugins_allow_code` | 解析，无代码加载器 |

`GET /api/config/extensions` 返回如实状态：

```json
{
  "enabled": true,
  "discovered": [],
  "load_report": {"loaded": [], "disabled": [], "failed": []}
}
```

`discovered` 与 `load_report` 当前始终为空。

## extensions_dirs 与技能

`skills.FromConfig(home, cfg.ExtensionsDirs, workspace, namespace)` 把每个 `extensions_dirs` 目录追加到技能搜索根：

```text
${HOME}/skills
${HOME}/../.agents/skills
extensions_dirs...
<workspace>/.agents/skills
```

因此扩展目录的角色是**共享技能仓库**，不是插件包目录。目录内的 `SKILL.md`、`workflow.yaml`、`*.workflow.yaml` 会被正常发现；其他文件被忽略。

## 能力探测与缓存

Go 运行时的“能力”指模型能力，而不是可安装扩展：

- `go/internal/capabilities` 负责探测与缓存模型是否支持工具调用、JSON 模式、JSON Schema、并行工具调用、思考、流式选项
- 探测结果按模型、Base URL、API Key 哈希写入 `${AGENTNEXUS_HOME}/capability-cache/`
- `agent.NewLLMClient` 读取快照决定请求策略；失败时按退避时间重试
- 配置中的 `model_tool_calling` / `model_json_mode` / `model_thinking` 可覆盖探测结果

`capabilities` 包还定义了 tools / skills / MCP 的 generation 状态结构（`Runtime`、`State`），用于表示启停与重载状态；当前没有插件加载路径调用它，也没有 HTTP 路由暴露该状态。

## 扩展点

当前受支持的扩展方式：

| 方式 | 入口 |
| --- | --- |
| 技能 | `${AGENTNEXUS_HOME}/skills/`、`extensions_dirs`、`<workspace>/.agents/skills/` |
| 命令钩子 | `config.yaml` 的 `hooks:`、`hooks.yaml` |
| 外部工具/资源/提示词 | MCP 服务器 |
| 模型能力覆盖 | `model_*` 配置与能力缓存 |

不存在受支持的“加载任意可执行插件代码”路径。新增运行时组件需要修改 Go 源码并重新构建。

## 相关代码

| 文件 | 职责 |
| --- | --- |
| `go/internal/skills/skills.go` | 技能根目录与发现，消费 `extensions_dirs` |
| `go/internal/capabilities/discovery.go` | 模型能力探测缓存 |
| `go/internal/capabilities/runtime.go` | tools / skills / MCP 状态结构 |
| `go/internal/server/routes_misc.go` | `GET /api/config/extensions` |
| `go/internal/config/types.go` | `extensions_*` 与 `plugins_*` 字段 |