# 运行时模块

装配是固定的。`go/internal/app` 在 `NewRuntime` 与 `Session.initializeSession` 中按代码顺序创建组件，没有配置开关能禁用或替换它们，也没有工厂加载机制。旧配置里的 `modules:` 块会被静默忽略。要改变装配，改这两个函数并重新编译。

## 装配顺序

`app.NewRuntime(cfg)` 依次创建：

```text
store.OpenMemory(cfg.MemoryDBPath)
skills.FromConfig + skills.NewService
hooks.NewManager
mcp.NewManager
eval.NewService（Runner 回填为 Runtime.evalRunner）
```

`initializeSession` 再为每个会话创建：

```text
store.NewVersionManager
tools.NewTodoList（直接复用 MemoryStore 的 *sql.DB）
agent.NewLLMClient
memory.NewShortTerm / NewLongTerm / NewManager
tools.NewSessionRegistry + SetApprovalHandler
tools.NewToolkit + RegisterCoreTools + RegisterWebTools + MCP.RegisterTools + registerSubagentTool
agent.New（注入 Hooks / PlanMode / ContextRecorder / MCPContextProvider）
registerPlanModeTool（使用 RegisterWithReview 提交完整计划）
```

`nexus serve` 启动时额外调用 `runtime.MCP.Start()`。`Runtime.Close()` 逆序关闭会话记忆管理器、MCP 客户端与记忆数据库。

## 组件与实现包

| 能力 | 实现包 | 持有者 |
| --- | --- | --- |
| Agent 执行循环 | `internal/agent` | `Session.Agent` |
| ReAct 状态机与决策 | `internal/react` | 由 `agent.Agent` 驱动 |
| 短期记忆 | `internal/memory`（`ShortTerm`） | `Session.Memory` |
| 长期记忆 | `internal/memory`（`LongTerm`，SQLite） | `Session.Memory` |
| 评估 | `internal/eval` | `Runtime.Eval` |
| 观测 | `internal/trace` + `internal/observability` | `agent.Tracer`、`tools.Registry` 审计 |

## 替换一个实现

Go 没有声明式替换机制。替换方式是改装配函数里的构造调用，然后重新编译。以下是当前的具体耦合点：

| 组件 | 组装位置 |
| --- | --- |
| Agent | `app.Session.initializeSession` → `agent.New` |
| 短期记忆 | `app.Session.initializeSession` → `memory.NewShortTerm` |
| 长期记忆 | `app.Session.initializeSession` → `memory.NewLongTerm` |
| 评估 | `app.NewRuntime` → `eval.NewService` |
| 观测 | `agent.New` 内的 tracer 与 `tools.Registry` 审计 |

服务读取统一走 `Runtime` 的访问器：`Settings`、`SkillService`、`MCPService`、`HookService`、`EvalService`、`MemoryDB`。配置更新只能走 `Runtime.ApplyConfig`：它持有运行时写锁、替换配置快照并重建各会话的 LLM 客户端。有任务正在执行时 `ApplyConfig` 返回 `ErrSessionRunning`，HTTP 层映射为 409 `run_in_progress`，配置文件也不会被改写。

## 不可用错误

长期记忆初始化失败时，依赖 `Runtime.LongTermMemory()` 的接口返回：

```json
{"error": {"code": "module_unavailable", ...}}
```

HTTP 状态为 503。该错误来自数据库或初始化失败，不是配置开关。其他组件没有统一的 `ModuleUnavailable` 类型。

## 依赖方向

包级依赖方向由 `go/guard/import_direction_test.go` 固化：新增跨层 import 会先让该测试变红，只有显式声明在允许矩阵里才能通过。源码注释由 `go/guard/comments_test.go` 固化：除声明上的文档注释与机器指令外，任何 `//` 注释都会让测试失败。

## 验证

```text
go test ./internal/config ./internal/app ./guard
```
