import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import type { AttachmentRef, RuntimeStatus } from '../../services/api'
import { prependHistoryPage, type HistoryPage } from '../../utils/historyTransform'
import { createSessionRuntime } from './sessionRuntime'
import { createEmptySession, type Message, type SessionState, type UpdateSession } from './sessionState'

export type { Message, SubagentMeta } from './sessionState'

type SessionView = Pick<SessionState,
  'modelName' | 'runtimeStatus' | 'cwd' | 'toolCount' | 'todoCount' | 'messages' | 'historyBefore' |
  'isRunning' | 'currentRunId' | 'confirmRequest' | 'msgCounter' | 'pendingSubmission' | 'recovery' |
  'recoveryNotice' | 'connectionState' | 'stopState' | 'animatedIds'>

export interface SessionManagerContextType extends SessionView {
  sessionId: string | null
  setSessionId: (id: string | null) => void
  setModelName: (name: string | null) => void
  setRuntimeInfo: (sessionId: string, info: RuntimeStatus | null) => void
  setCwd: (cwd: string | null) => void
  setToolCount: (count: number) => void
  setTodoCount: (count: number) => void
  applyHistoryPage: (sid: string, page: HistoryPage, next?: string, before?: string, reload?: boolean) => void
  setMessages: React.Dispatch<React.SetStateAction<Message[]>>
  incrementMsgCounter: () => number
  sendMessage: (text: string, attachments?: AttachmentRef[]) => boolean
  retrySubmission: () => void
  refreshRecovery: () => void
  retrySave: () => void
  cancelRun: () => void
  confirmToolCall: (approved: boolean) => void
  processQueue: () => void
  queueMessage: (text: string, attachments?: AttachmentRef[]) => void
  resetForSessionSwitch: () => void
  getCachedMessages: (sessionId: string) => Message[] | null
  clearCachedMessages: (sessionId: string) => void
  activateSession: (sessionId: string) => void
  getSessionState: (sessionId: string) => SessionState | null
  getLiveSessionState: (sessionId: string) => SessionState | null
  getLiveDisplayMessages: (sessionId: string) => Message[] | null
  isSessionRunning: (sessionId: string) => boolean
  sessions: Map<string, SessionState>
}

function displayMessages(state: SessionState): Message[] {
  if (!state.step) return state.messages
  const { process, answer } = state.step
  return [...state.messages, ...process, ...(answer ? [answer] : [])]
}

function mergeHistory(prev: SessionState, page: HistoryPage, next?: string, before?: string, reload?: boolean): SessionState {
  if (before && before !== prev.historyBefore) return prev
  if (!before && !reload && prev.historyLoaded) return prev
  if (reload && (prev.isRunning || prev.step)) return prev
  const existing = reload ? { messages: [] } : { messages: prev.messages, leadingReaction: prev.historyReaction }
  const merged = prependHistoryPage(page, existing, !before)
  const animatedIds = new Set(prev.animatedIds)
  for (const row of page.messages) animatedIds.add(row.id)
  return {
    ...prev, animatedIds, messages: merged.messages, historyLoaded: true, historyBefore: next,
    historyReaction: next ? merged.leadingReaction : undefined,
  }
}

function sessionView(state?: SessionState): SessionView {
  return {
    modelName: state?.modelName ?? null,
    runtimeStatus: state?.runtimeStatus ?? null,
    cwd: state?.cwd ?? null,
    toolCount: state?.toolCount ?? 0,
    todoCount: state?.todoCount ?? 0,
    messages: state ? displayMessages(state) : [],
    historyBefore: state?.historyBefore,
    isRunning: state?.isRunning ?? false,
    currentRunId: state?.currentRunId ?? null,
    pendingSubmission: state?.pendingSubmission ?? null,
    recovery: state?.recovery ?? null,
    recoveryNotice: state?.recoveryNotice ?? null,
    connectionState: state?.connectionState ?? 'disconnected',
    stopState: state?.stopState ?? 'idle',
    confirmRequest: state?.confirmRequest ?? null,
    msgCounter: state?.msgCounter ?? 0,
    animatedIds: state?.animatedIds ?? new Set(),
  }
}

const noop = () => {}
const SessionContext = createContext<SessionManagerContextType>({
  ...sessionView(), sessionId: null, sessions: new Map(),
  setSessionId: noop, setModelName: noop, setRuntimeInfo: noop, setCwd: noop, setToolCount: noop, setTodoCount: noop,
  setMessages: noop, applyHistoryPage: noop, incrementMsgCounter: () => 0,
  sendMessage: () => false, retrySubmission: noop, refreshRecovery: noop, retrySave: noop,
  cancelRun: noop, confirmToolCall: noop, processQueue: noop, queueMessage: noop,
  resetForSessionSwitch: noop, clearCachedMessages: noop, activateSession: noop,
  getCachedMessages: () => null, getSessionState: () => null, getLiveSessionState: () => null,
  getLiveDisplayMessages: () => null, isSessionRunning: () => false,
})

export function useSession() {
  return useContext(SessionContext)
}

export default function SessionManager({ children }: { children: ReactNode }) {
  const [sessions, setSessions] = useState(() => new Map<string, SessionState>())
  const [sessionId, setActive] = useState<string | null>(null)
  const current = useRef({ sessions, sessionId })
  current.current = { sessions, sessionId }

  const update = useCallback<UpdateSession>((sid, change) => {
    setSessions(prev => {
      const state = prev.get(sid)
      if (!state) return prev
      const next = change(state)
      return next === state ? prev : new Map(prev).set(sid, next)
    })
  }, [])

  const getLiveSessionState = useCallback((sid: string) => current.current.sessions.get(sid) ?? null, [])
  const getLiveDisplayMessages = useCallback((sid: string) => {
    const state = getLiveSessionState(sid)
    return state ? displayMessages(state) : null
  }, [getLiveSessionState])

  const [runtime] = useState(() => createSessionRuntime({ update, session: getLiveSessionState, active: () => current.current.sessionId }))
  useEffect(() => {
    for (const sid of sessions.keys()) runtime.connect(sid)
  }, [sessions, runtime])
  useEffect(() => runtime.dispose, [runtime])

  const activateSession = useCallback((sid: string) => {
    runtime.flush(sid)
    const initial = getLiveSessionState(sid) ?? createEmptySession(sid)
    setSessions(prev => {
      const state = prev.get(sid) ?? initial
      return new Map(prev).set(sid, { ...state, unreadCount: 0, pendingConfirm: false })
    })
    setActive(sid)
  }, [runtime, getLiveSessionState])

  const setSessionId = useCallback((sid: string | null) => {
    if (sid) activateSession(sid)
    else setActive(null)
  }, [activateSession])

  const setRuntimeInfo = useCallback((sid: string, info: RuntimeStatus | null) => {
    update(sid, prev => ({
      ...prev, runtimeStatus: info, modelName: info ? info.model_id.split('/').pop() || info.model_id : prev.modelName,
    }))
  }, [update])

  const setMessages = useCallback((value: React.SetStateAction<Message[]>) => {
    const sid = current.current.sessionId
    if (!sid) return
    runtime.reset(sid)
    update(sid, prev => {
      const messages = typeof value === 'function' ? value(prev.messages) : value
      return {
        ...prev, messages, step: null,
        ...(!messages.length && { historyBefore: undefined, historyReaction: undefined, historyLoaded: false }),
      }
    })
  }, [update, runtime])

  const applyHistoryPage = useCallback<SessionManagerContextType['applyHistoryPage']>((sid, page, next, before, reload) => {
    update(sid, prev => mergeHistory(prev, page, next, before, reload))
  }, [update])

  const actions = useMemo(() => {
    function patch(fields: Partial<Pick<SessionState, 'modelName' | 'cwd' | 'toolCount' | 'todoCount'>>) {
      const sid = current.current.sessionId
      if (sid) update(sid, prev => ({ ...prev, ...fields }))
    }
    function withActive(action: (sid: string) => void) {
      return () => {
        const sid = current.current.sessionId
        if (sid) return action(sid)
      }
    }
    return {
      setModelName: (modelName: string | null) => patch({ modelName }),
      setCwd: (cwd: string | null) => patch({ cwd }),
      setToolCount: (toolCount: number) => patch({ toolCount }),
      setTodoCount: (todoCount: number) => patch({ todoCount }),
      retrySubmission: withActive(runtime.retrySubmission),
      refreshRecovery: withActive(runtime.refresh),
      retrySave: withActive(runtime.retrySave),
    }
  }, [runtime, update])

  const commands = useMemo(() => ({
    incrementMsgCounter: () => sessionId ? runtime.nextId(sessionId) : 0,
    sendMessage: (text: string, attachments?: AttachmentRef[]) => !!sessionId && runtime.submit(sessionId, text, attachments),
    queueMessage: (text: string, attachments?: AttachmentRef[]) => { if (sessionId) runtime.queue(sessionId, text, attachments) },
    cancelRun: () => { if (sessionId) runtime.cancel(sessionId) },
    confirmToolCall: (approved: boolean) => { if (sessionId) runtime.confirm(sessionId, approved) },
    processQueue: () => { if (sessionId) runtime.processQueue(sessionId) },
  }), [sessionId, runtime])

  const lookup = useMemo(() => ({
    getSessionState: (sid: string) => sessions.get(sid) ?? null,
    getCachedMessages: (sid: string) => sessions.get(sid)?.messages ?? null,
    isSessionRunning: (sid: string) => sessions.get(sid)?.isRunning ?? false,
  }), [sessions])

  return (
    <SessionContext.Provider value={{
      ...sessionView(sessionId ? sessions.get(sessionId) : undefined), ...actions, ...commands, ...lookup,
      sessions, sessionId, activateSession, setSessionId, setRuntimeInfo, setMessages, applyHistoryPage,
      getLiveSessionState, getLiveDisplayMessages, resetForSessionSwitch: noop, clearCachedMessages: noop,
    }}>
      {children}
    </SessionContext.Provider>
  )
}
