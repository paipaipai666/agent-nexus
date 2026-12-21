> **[中文](ReAct-Agent.md) | [English](ReAct-Agent.en.md)**

# 🤖 ReAct Agent 执行引擎

## FSM 状态机

Agent 的执行循环由一个 **6 状态 × 14 规则** 的 FSM 驱动，而非简单的 while 循环。状态与转移表定义在 `go/internal/react`，执行循环由 `go/internal/agent` 的 `agent.Agent` 提供。

| 状态 | 含义 | 进入条件 |
|------|------|----------|
| `StateInit` | 初始化：建上下文、选协议档位 | 收到用户问题 |
| `StateAwaitModel` | 一轮模型往返 + 解释成标准化决策 | 循环体（`EventNone` auto-advance 自环） |
| `StateExecuteTool` | 执行整批工具 | 模型请求了工具（原生 tool_calls 或协议 JSON） |
| `StateRecover` | 重试 / 降档 / 兜底提取 / 终止 | 本轮输出不可用（`EventFault`） |
| `StateAnswer` | 交最终答案（FSM 保留 `EventAnswerVetoed` 回退路径） | 有最终 answer |
| `StateDone` | 结束 | 无条件落点 / `EventAbort` |

协议档位（原生工具 / JSON Mode / Prompt JSON）不再是状态，而是 `RunState.Strategy` 的内部属性。

## 执行流程

```
用户问题 → INIT → AWAIT_MODEL（每轮：调用 LLM + 解释输出）
    │
    ├── TOOLS_REQUESTED → EXECUTE_TOOL（按模型给出的顺序逐批执行）
    │     ├── TOOLS_DONE → AWAIT_MODEL（继续）
    │     ├── ANSWER_READY → ANSWER（本批 todo_update 关闭全部 todo）
    │     └── FAULT → RECOVER
    │
    ├── ANSWER_READY → ANSWER
    │
    └── FAULT → RECOVER
          ├── ROUND_READY（重试加提示 / 换策略档位）→ AWAIT_MODEL
          ├── ANSWER_READY（从原始文本兜底提取）→ ANSWER
          └── ABORT → DONE

ANSWER → 完成检查 → DONE
    └── ANSWER_VETOED → AWAIT_MODEL
```

`StateAnswer` 检查本轮工具结果、联网调研来源与引用、文件写入后的验证、本轮待办项及 `agent_stop` 的拦截结果。缺少依据时，Agent 补充具体原因并继续执行。每轮任务最多驳回两次，受最大步数限制。权限拒绝不会触发自动重试。普通问答不额外请求模型。

未完成时，`blocked` 表示执行受阻，`partial` 表示部分完成。两者都保留答复和原因，并跳过成功任务的长期记忆提取。检查基于可观察事件和关键词，仍需核对来源是否支持结论。

## LLM 策略三级降级

运行时检测模型能力，失败后降级，能力证据跨会话缓存：

| 等级 | 策略 | 依赖条件 |
|------|------|----------|
| 1 | **Native Tool Calling** | 模型支持或未知 `tools` + `tool_choice="auto"` |
| 2 | **JSON Mode** | 模型支持或未知 `response_format={"type":"json_object"}` |
| 3 | **Prompt JSON** | 系统提示嵌入 JSON 格式指令 |

检测来源：用户配置覆盖 → `capabilities` 探测缓存/探测 → `react.DefaultCapabilities` 保守默认。没有静态模型前缀注册表。

## JSON 解析容错

`jsonx.Parse()` 的多级流水线：

1. **直接解码**：先尝试 `json.Unmarshal`
2. **Markdown 代码块提取**：从 ```` ```json ... ``` ```` 中抽取
3. **尾逗号修复**：`re.sub` 等价的正则替换后重试
4. **中文/英文符号归一化**：中文引号、逗号、冒号、括号 → ASCII
5. **括号深度匹配与修复**：扫描最外层 `{...}`，修复字符串内部换行后重试

失败时返回 `{"type": "error", "reason": ...}`。`react.InterpretJSON` / `InterpretNative` 进一步把结果分为工具调用、答案或可重试故障。

## LLMClient 设计

- **传输**：OpenAI 兼容 `/chat/completions` SSE；base URL 含 `anthropic.com` 时走 Anthropic Messages SSE
- **重试**：最多 3 次（`MaxRetries`），指数退避 `2^attempt` 秒并加抖动，仅重试瞬时错误
- **冷却**：同一 provider/model 连续 3 次失败后冷却 60 秒
- **截断检测**：`finish_reason in ("length", "max_tokens")`
- **思考模式**：模型支持时启用；强度由 `model_thinking_effort`（none/low/medium/high）控制
- **能力门控**：`SessionCapabilityTracker` 在会话内禁用连续失败的协议特性

> 见 [Tool-Governance](Tool-Governance.md) 了解工具治理，[Memory-System](Memory-System.md) 了解记忆管线。