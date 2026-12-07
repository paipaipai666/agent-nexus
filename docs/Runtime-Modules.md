# 运行时模块

`go/internal/config` 定义了 `modules` 配置块，`go/internal/app` 负责实际装配。当前 Go 运行时采用**固定组合**：组件在 `app.NewRuntime` 与 `initializeSession` 中按代码顺序创建，`modules.*.enabled` 不会关闭组件，`factory` 也没有加载器。

## 配置

```yaml
modules:
  agent:
    enabled: true
  short_term:
    enabled: true
  long_term:
    enabled: true
  wiki:
    enabled: false
  evaluation:
    enabled: true
  observability:
    enabled: true
```

| 模块 | 默认启用 | Go 中的实际实现 |
| --- | --- | --- |
| `agent` | `true` | `go/internal/agent` + `go/internal/agents` 状态机 |
| `short_term` | `true` | `go/internal/memory` 的 `ShortTerm` |
| `long_term` | `true` | `go/internal/memory` 的 `LongTerm`，SQLite + 向量检索 |
| `wiki` | `false` | `go/internal/wiki` |
| `evaluation` | `true` | `go/internal/eval` |
| `observability` | `true` | `go/internal/trace` 与工具审计 |

每项还接受 `factory` 字段，但 Go 没有工厂注册或反射加载机制，值会被解析后忽略。显式写出的模块块若省略 `enabled`，按 `true` 解析。

`modules.wiki.enabled` 与顶层 `wiki_enabled` 保持同步：YAML 中未写 `modules.wiki` 时，模块值取 `wiki_enabled`；写了则以 `modules.wiki` 为准，并把结果回写到 `wiki_enabled`。这是模块配置唯一影响运行配置的行为。

## 启动装配

`app.NewRuntime(cfg)` 固定创建：

```text
store.OpenMemory(cfg.MemoryDBPath)
store.OpenCatalog(cfg.RAGCatalogDBPath)
rag.NewService(...)             + Embedder / Reranker / LLM
wiki.NewService(...)
skills.FromConfig(...)
hooks.NewManager(...)
mcp.NewManager(cfg)
eval.NewService(cfg.TracesDir, ...)
```

`initializeSession` 再为每个会话创建：

```text
memory.NewShortTerm(...)
memory.NewLongTerm(...)
memory.NewManager(...)
tools.NewRegistry() + Toolkit
agent.New(...)
```

`nexus serve` 在启动时额外调用 `runtime.MCP.Start()`。

`Runtime.Close()` 停止已创建会话的记忆管理器后台抽取，关闭 MCP 客户端、记忆数据库与目录数据库。

## 关闭模块的行为

由于组件固定创建：

- `modules.agent.enabled: false` 不会移除 agent；会话仍按代码路径装配
- `modules.short_term.enabled: false` 不会跳过短期记忆
- `modules.long_term.enabled: false` 不会跳过长期记忆
- `modules.wiki.enabled: false` 不会阻止 Wiki 服务创建；Wiki HTTP 路由仍可访问
- `modules.evaluation.enabled: false` 不会禁用评测路由
- `modules.observability.enabled: false` 不会关闭 trace 或工具审计

需要真正禁用某项能力时，使用对应的功能配置（如 `mcp_enabled`、`shell_enabled`；`wiki_enabled` 当前只同步模块配置，不关闭 Wiki 服务），或修改 `app.NewRuntime` / `initializeSession` 的装配代码。

## 替代实现

Go 没有“在配置中声明替代实现”的机制：

- 没有配置声明式替代实现、工厂注册、模块上下文或热替换机制
- 没有统一的模块加载/不可用错误类型
- 不存在运行中热替换

替代 agent、记忆、Wiki、评测或观测实现的方式是实现对应包已导出的接口，并在 `app.NewRuntime` 或 `initializeSession` 的组装边界替换构造调用，然后重新编译。当前代码中的具体耦合点：

| 组件 | 组装位置 |
| --- | --- |
| Agent | `app.initializeSession` → `agent.New` |
| 短期记忆 | `app.initializeSession` → `memory.NewShortTerm` |
| 长期记忆 | `app.initializeSession` → `memory.NewLongTerm` |
| Wiki | `app.NewRuntime` → `wiki.NewService` |
| 评测 | `app.NewRuntime` → `eval.NewService` |
| 观测 | `agent.New` 使用的 tracer 与 `tools.Registry` 审计 |

## 不可用错误

`POST /api/memory/search` 在长期记忆初始化失败时返回：

```json
{"error": {"code": "module_unavailable", ...}}
```

HTTP 状态为 503。该错误来自 `Runtime.LongTermMemory()` 的数据库/初始化失败，不是 `modules` 开关。其他组件没有统一的 `ModuleUnavailable` 类型。

## 验证

```text
go test ./internal/config
go test ./internal/app
```

配置测试覆盖默认值、环境变量填充、校验边界与 Wiki 同步；应用测试覆盖运行时装配、会话初始化与关闭。