import type { AttachmentRef, RuntimeStatus } from '../../services/api'
import { getPendingSubmission, getRecoveryCopy, type PendingSubmission, type RunRecovery } from '../../services/recovery'
import type { SubagentStatus } from '../../services/subagentWorkspace'

export interface Message {
  id: string
  role: 'user' | 'assistant' | 'system' | 'tool'
  content: string
  runId?: string
  clientMessageId?: string
  toolName?: string
  toolCallId?: string
  toolStatus?: 'running' | 'done' | 'error'
  toolArgs?: Record<string, unknown>
  toolResult?: string
  toolDurationMs?: number
  toolRisk?: string
  attachments?: AttachmentRef[]
  reaction?: { emoji: string; comment: string }
  timestamp: Date
  timestampEstimated?: boolean
}

export interface SubagentMeta {
  id: string
  name: string
  role: string
  task: string
  status: SubagentStatus
  currentTool?: string
  updatedAt?: number
  latestProgress?: string
}

export interface ConfirmationRequest {
  summary: string
  id: string
  runId: string
  expiresAt: number
  status: 'awaiting' | 'sending' | 'timed-out' | 'failed'
}

export interface SessionState {
  sessionId: string
  messages: Message[]
  historyLoaded?: boolean
  historyReaction?: Message['reaction']
  historyBefore?: string
  step: { process: Message[]; answer: Message | null } | null
  isRunning: boolean
  currentRunId: string | null
  confirmRequest: ConfirmationRequest | null
  msgCounter: number
  currentAssistantId: string | null
  currentReasoningId: string | null
  modelName: string | null
  runtimeStatus: RuntimeStatus | null
  cwd: string | null
  toolCount: number
  todoCount: number
  unreadCount: number
  pendingConfirm: boolean
  subagents: Map<string, SubagentMeta>
  animatedIds: Set<string>
  messageQueue: { text: string; attachments?: AttachmentRef[] }[]
  pendingSubmission: PendingSubmission | null
  recovery: RunRecovery | null
  recoveryNotice: string | null
  connectionState: 'connecting' | 'connected' | 'disconnected'
  stopState: 'idle' | 'requesting' | 'unknown'
}

export type UpdateSession = (sid: string, update: (prev: SessionState) => SessionState) => void

export function commitStep(prev: SessionState, opts: { answerContent?: string; discardAnswer?: boolean } = {}): SessionState {
  if (!prev.step) return prev
  const { process, answer } = prev.step
  const committedAnswer = answer && !opts.discardAnswer ? [{ ...answer, content: opts.answerContent ?? answer.content }] : []
  return { ...prev, messages: [...prev.messages, ...process, ...committedAnswer], step: null }
}

export function createEmptySession(sessionId: string): SessionState {
  return {
    sessionId,
    messages: [],
    step: null,
    isRunning: false,
    currentRunId: null,
    confirmRequest: null,
    msgCounter: 0,
    currentAssistantId: null,
    currentReasoningId: null,
    modelName: null,
    runtimeStatus: null,
    cwd: null,
    toolCount: 0,
    todoCount: 0,
    unreadCount: 0,
    pendingConfirm: false,
    subagents: new Map(),
    animatedIds: new Set(),
    messageQueue: [],
    pendingSubmission: getPendingSubmission(sessionId),
    recovery: getRecoveryCopy(sessionId),
    recoveryNotice: null,
    connectionState: 'connecting',
    stopState: 'idle',
  }
}
