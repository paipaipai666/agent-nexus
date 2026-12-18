import { wsPool } from '../../services/ws'
import type { ConfirmationRequest, Message, SessionState, UpdateSession } from './sessionState'

interface ConfirmationFrame {
  confirmation_id?: string
  run_id?: string
  summary?: string
  timeout_sec?: number
  expires_at?: number
}

function readRequest(data: ConfirmationFrame, currentRun: string, now: number): ConfirmationRequest {
  const id = typeof data.confirmation_id === 'string' ? data.confirmation_id : ''
  const runId = typeof data.run_id === 'string' ? data.run_id : currentRun
  const timeout = typeof data.timeout_sec === 'number' && Number.isFinite(data.timeout_sec) ? Math.max(0, data.timeout_sec) * 1000 : 0
  const expiresAt = typeof data.expires_at === 'number' && Number.isFinite(data.expires_at) ? data.expires_at : now + timeout
  const summary = typeof data.summary === 'string' ? data.summary : ''
  return { id, runId, summary, expiresAt, status: id && runId && expiresAt > now ? 'awaiting' : 'timed-out' }
}

function matches(request: ConfirmationRequest, data: ConfirmationFrame) {
  return (!data.confirmation_id || request.id === data.confirmation_id) && (!data.run_id || request.runId === data.run_id)
}

export function subscribeConfirmations(sid: string, update: UpdateSession, nextId: () => number, current: () => SessionState | null) {
  let expiry: ReturnType<typeof setTimeout> | undefined
  let pending: ConfirmationRequest | undefined
  function clear() {
    clearTimeout(expiry)
    pending = undefined
  }

  const request = wsPool.on(sid, 'confirm_request', data => {
    clear()
    const now = Date.now()
    const confirmRequest = readRequest(data, wsPool.getConnection(sid)?.runId ?? current()?.currentRunId ?? '', now)
    const { id, runId, expiresAt } = confirmRequest
    const awaiting = confirmRequest.status === 'awaiting'
    update(sid, prev => ({ ...prev, confirmRequest, pendingConfirm: awaiting }))
    if (!awaiting) return
    pending = confirmRequest
    expiry = setTimeout(() => {
      update(sid, prev => prev.confirmRequest && prev.confirmRequest.id === id && prev.confirmRequest.runId === runId
        ? { ...prev, confirmRequest: { ...prev.confirmRequest, status: 'timed-out' }, pendingConfirm: false } : prev)
    }, expiresAt - now)
  })

  const result = wsPool.on(sid, 'confirm_result', data => {
    const resolved = data.status === 'accepted' || (data.status === 'rejected' && data.approved === false)
    if (!data.confirmation_id) return
    if (pending && matches(pending, data)) clear()
    update(sid, prev => {
      const active = prev.confirmRequest
      if (!active || !matches(active, data)) return prev
      return {
        ...prev, confirmRequest: resolved ? null : { ...active, status: 'timed-out' },
        pendingConfirm: false, recoveryNotice: resolved ? null : data.message,
      }
    })
  })

  const timeout = wsPool.on(sid, 'confirm_timeout', data => {
    if (pending && matches(pending, data)) clear()
    const message: Message = { id: `ct-${nextId()}`, role: 'system', content: data.message || '工具确认超时，已自动拒绝', timestamp: new Date() }
    update(sid, prev => {
      const active = prev.confirmRequest
      if (!active || !matches(active, data)) return prev
      return { ...prev, confirmRequest: { ...active, status: 'timed-out' }, pendingConfirm: false, messages: [...prev.messages, message] }
    })
  })

  return () => { clear(); request(); result(); timeout() }
}
