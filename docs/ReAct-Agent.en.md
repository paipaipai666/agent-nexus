> **[中文](ReAct-Agent.md) | [English](ReAct-Agent.en.md)**

# 🤖 ReAct Agent Execution Engine

## FSM State Machine

The agent's execution loop is driven by a **6-state × 14-rule** FSM, not a simple while loop. States and the transition table live in `go/internal/react`; the execution loop is provided by `agent.Agent` in `go/internal/agent`.

| State | Meaning | Entry Condition |
|------|------|----------|
| `StateInit` | Build context, pick protocol tier | User question received |
| `StateAwaitModel` | One model round-trip + interpret the output | Loop body (`EventNone` auto-advance self-loop) |
| `StateExecuteTool` | Run the tool batch | Model requested tools (native tool_calls or protocol JSON) |
| `StateRecover` | Retry / degrade / salvage / abort | This round's output is unusable (`EventFault`) |
| `StateAnswer` | Deliver the final answer (FSM keeps the `EventAnswerVetoed` return path) | Final answer ready |
| `StateDone` | Done | Unconditional landing / `EventAbort` |

The protocol tier (native tools / JSON mode / prompt JSON) is no longer a set of states — it is an attribute of `RunState.Strategy`.

## Execution Flow

```
User question → INIT → AWAIT_MODEL (per round: call LLM + interpret)
    │
    ├── TOOLS_REQUESTED → EXECUTE_TOOL (execute in the order the model gave)
    │     ├── TOOLS_DONE → AWAIT_MODEL (continue)
    │     ├── ANSWER_READY → ANSWER (this batch's todo_update closed all todos)
    │     └── FAULT → RECOVER
    │
    ├── ANSWER_READY → ANSWER
    │
    └── FAULT → RECOVER
          ├── ROUND_READY (retry with a hint / swap protocol tier) → AWAIT_MODEL
          ├── ANSWER_READY (salvage from raw text) → ANSWER
          └── ABORT → DONE

ANSWER → Completion check → DONE
    └── ANSWER_VETOED → AWAIT_MODEL
```

`StateAnswer` checks tool results, sources and citations for web research, verification after file writes, current task items and the `agent_stop` decision. Missing evidence can trigger up to two vetoes per turn within the step budget. Permission denials do not trigger automatic retries. Simple questions need no extra model call.

`blocked` indicates an obstacle and `partial` indicates incomplete progress. Both retain the response and reason and skip successful-task memory extraction. The checks use events and keywords. Verify that cited sources actually support the conclusion.

## LLM Strategy 3-Tier Degradation

Capabilities are detected at runtime, degraded after failures, and cached across sessions:

| Tier | Strategy | Dependency |
|------|------|----------|
| 1 | **Native Tool Calling** | Model supports or is unknown for `tools` + `tool_choice="auto"` |
| 2 | **JSON Mode** | Model supports or is unknown for `response_format={"type":"json_object"}` |
| 3 | **Prompt JSON** | System prompt embeds JSON format instructions |

Detection sources: user config overrides → `capabilities` probe cache/probe → conservative `react.DefaultCapabilities`. There is no static model-prefix registry.

## JSON Parsing Fault Tolerance

`jsonx.Parse()` multi-stage pipeline:

1. **Direct decode**: try `json.Unmarshal` first
2. **Markdown code block extraction**: extract from ```` ```json ... ``` ````
3. **Trailing comma fix**: regex replace then retry
4. **Chinese/English symbol normalization**: Chinese quotes, commas, colons, brackets → ASCII
5. **Bracket depth matching and repair**: scan the outermost `{...}`, fix newlines inside strings, retry

On failure it returns `{"type": "error", "reason": ...}`. `react.InterpretJSON` / `InterpretNative` then classify the result as a tool call, answer, or retryable fault.

## LLMClient Design

- **Transport**: OpenAI-compatible `/chat/completions` SSE; Anthropic Messages SSE when the base URL contains `anthropic.com`
- **Retry**: Up to 3 times (`MaxRetries`), exponential backoff `2^attempt` seconds with jitter, transient errors only
- **Cooldown**: after 3 consecutive failures, the same provider/model cools down for 60 seconds
- **Truncation detection**: `finish_reason in ("length", "max_tokens")`
- **Thinking mode**: enabled when the model supports it; depth via `model_thinking_effort` (none/low/medium/high)
- **Capability gating**: `SessionCapabilityTracker` disables repeatedly failing protocol features within a session

> See [Tool Governance](Tool-Governance.en.md) for tool governance, [Memory System](Memory-System.en.md) for memory pipeline.