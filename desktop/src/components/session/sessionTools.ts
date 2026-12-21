import { toolResultText } from '../../utils/toolDisplay'
import { commitStep, type Message, type SessionState } from './sessionState'

interface ToolCall {
  run_id?: string
  seq?: number
  tool_name: string
  tool_call_id?: string
  arguments?: Record<string, unknown>
}

interface ToolResult extends ToolCall {
  error?: boolean
  result?: unknown
  duration_ms?: number
  risk_level?: string
}

function pendingIndex(state: SessionState, call: ToolCall) {
  const runId = call.run_id || state.currentRunId || undefined
  return state.messages.findIndex(m => {
    if (m.role !== 'tool' || m.runId !== runId || m.toolResult !== undefined) return false
    if (runId && call.tool_call_id) return m.toolCallId === call.tool_call_id
    return m.toolStatus === 'running' && (call.tool_call_id ? m.toolCallId === call.tool_call_id : m.toolName === call.tool_name)
  })
}

export function startTool(state: SessionState, call: ToolCall, id: string, timestamp: Date): SessionState {
  if (!call.seq && call.tool_call_id && pendingIndex(state, call) >= 0) return state
  const next = commitStep(state, { discardAnswer: true })
  const card: Message = {
    id, timestamp, role: 'tool', content: '', toolStatus: 'running',
    runId: call.run_id || state.currentRunId || undefined,
    toolName: call.tool_name, toolCallId: call.tool_call_id,
    toolArgs: call.arguments && typeof call.arguments === 'object' ? call.arguments : {},
  }
  return { ...next, messages: [...next.messages, card] }
}

export function finishTool(state: SessionState, result: ToolResult): SessionState {
  const index = pendingIndex(state, result)
  if (index < 0) return state
  const messages = [...state.messages]
  const content = toolResultText(result.result)
  messages[index] = {
    ...messages[index], content, toolResult: content,
    toolStatus: result.error ? 'error' : 'done',
    toolDurationMs: typeof result.duration_ms === 'number' ? result.duration_ms : undefined,
    toolRisk: result.risk_level || undefined,
  }
  return { ...state, messages }
}

export function settleTools(messages: Message[], runId: string | undefined, status: 'done' | 'error'): Message[] {
  return messages.map(m => m.role === 'tool' && m.toolStatus === 'running' && (!runId || !m.runId || m.runId === runId)
    ? { ...m, toolStatus: status } : m)
}
