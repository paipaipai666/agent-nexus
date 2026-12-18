import { api, type AttachmentRef } from '../../services/api'
import { getChatDraft, saveChatDraft } from '../../services/chatDrafts'
import { savePendingSubmission, type PendingSubmission } from '../../services/recovery'
import { wsPool } from '../../services/ws'
import { subscribeSession } from './sessionEvents'
import { createSessionRecovery } from './sessionRecovery'
import type { SessionState, UpdateSession } from './sessionState'
import { createSessionStreams } from './sessionStreams'

interface SessionOptions {
  update: UpdateSession
  session: (sid: string) => SessionState | null
  active: () => string | null
}

export function createSessionRuntime({ update, session, active }: SessionOptions) {
  const counters = new Map<string, number>()
  const pending = new Map<string, PendingSubmission>()
  const timers = new Map<string, ReturnType<typeof setTimeout>>()
  const subscriptions = new Map<string, () => void>()

  function nextId(sid: string) {
    const id = (counters.get(sid) ?? 0) + 1
    counters.set(sid, id)
    return id
  }

  function clearTimer(sid: string) {
    clearTimeout(timers.get(sid))
    timers.delete(sid)
  }

  function setPending(sid: string, submission: PendingSubmission | null) {
    savePendingSubmission(sid, submission)
    if (submission) pending.set(sid, submission)
    else pending.delete(sid)
    if (!submission || submission.phase === 'rejected') clearTimer(sid)
    update(sid, prev => ({ ...prev, pendingSubmission: submission }))
  }

  const streams = createSessionStreams(update, nextId)
  const recovery = createSessionRecovery({
    update, session, streams, pendingId: sid => pending.get(sid)?.id, clearPending: sid => setPending(sid, null),
  })

  function send(sid: string, submission: PendingSubmission) {
    clearTimer(sid)
    const connected = wsPool.isConnected(sid)
    const next: PendingSubmission = connected
      ? { ...submission, phase: 'waiting_ack', delivery: 'sent' }
      : { ...submission, phase: 'waiting_connection' }
    setPending(sid, next)
    if (connected && !wsPool.sendMessage(sid, next.text, next.attachments, next.id)) {
      setPending(sid, { ...next, phase: 'unknown', message: '发送回执未确认，原文和附件已保留。请查询发送状态。' })
      return
    }
    timers.set(sid, setTimeout(() => {
      timers.delete(sid)
      const current = pending.get(sid)
      if (current?.id !== next.id) return
      setPending(sid, {
        ...current, phase: connected ? 'unknown' : 'rejected',
        message: connected ? '等待发送回执超时，请先查询发送状态，原文和附件已保留。' : '连接等待超时，消息尚未发送。可以重新连接后重试。',
      })
    }, 15000))
  }

  function submit(sid: string, text: string, attachments?: AttachmentRef[]) {
    if (pending.has(sid) || session(sid)?.isRunning) return false
    const id = crypto.randomUUID()
    try { send(sid, { id, text, attachments: attachments ?? [], phase: 'waiting_connection', delivery: 'unsent' }) } catch {
      update(sid, prev => ({ ...prev, recoveryNotice: '无法保留待发送消息，草稿未清除。请检查磁盘空间后重试。' }))
      return false
    }
    recovery.begin(sid)
    streams.reset(sid)
    const message = { id: `u-${nextId(sid)}`, clientMessageId: id, role: 'user' as const, content: text, attachments, timestamp: new Date() }
    update(sid, prev => ({ ...prev, step: null, messages: [...prev.messages, message], isRunning: false, recovery: null, recoveryNotice: null }))
    window.dispatchEvent(new Event('session-updated'))
    return true
  }

  function retrySubmission(sid: string) {
    const submission = pending.get(sid)
    if (!submission) return
    try { send(sid, submission) } catch {
      update(sid, prev => ({ ...prev, recoveryNotice: '无法保留发送状态，请检查存储空间' }))
    }
  }

  function cancel(sid: string) {
    const run = session(sid)?.currentRunId
    const submission = pending.get(sid)
    if (submission?.delivery === 'unsent') {
      const key = `session:${sid}`
      const draft = getChatDraft(key)
      const attachments = submission.attachments.filter(file => !draft.attachments.some(existing => existing.path === file.path))
      saveChatDraft(key, { text: [draft.text, submission.text].filter(Boolean).join('\n\n'), attachments: [...draft.attachments, ...attachments] })
      setPending(sid, null)
      update(sid, prev => ({ ...prev, recoveryNotice: '已取消待发送请求，原文和附件已恢复到草稿。' }))
      return
    }
    if (!submission && !run) return
    update(sid, prev => ({ ...prev, stopState: 'requesting', recoveryNotice: '正在请求停止，待当前工具结束后确认结果。' }))
    if (!wsPool.cancel(sid, run ?? null, submission?.id)) {
      if (submission) {
        void api.cancelSubmission(sid, submission.id).then(() => {
          if (pending.get(sid)?.id === submission.id) return recovery.refresh(sid)
        }).catch(() => {
          if (pending.get(sid)?.id === submission.id) update(sid, prev => ({ ...prev, stopState: 'unknown', recoveryNotice: '停止回执未确认，请查询任务状态。' }))
        })
      } else update(sid, prev => ({ ...prev, stopState: 'unknown', recoveryNotice: '连接已断开，请重连后查询任务状态。' }))
    }
    clearTimer(sid)
    timers.set(sid, setTimeout(() => {
      timers.delete(sid)
      if (run && session(sid)?.currentRunId !== run) return
      update(sid, prev => ({ ...prev, stopState: prev.isRunning || prev.pendingSubmission ? 'unknown' : 'idle' }))
      void recovery.refresh(sid)
    }, 5000))
  }

  function queue(sid: string, text: string, attachments?: AttachmentRef[]) {
    const message = { id: `q-${nextId(sid)}`, role: 'system' as const, content: `[Queued] ${text}`, timestamp: new Date() }
    update(sid, prev => ({ ...prev, messageQueue: [...prev.messageQueue, { text, attachments }], messages: [...prev.messages, message] }))
  }

  function processQueue(sid: string) {
    const next = session(sid)?.messageQueue[0]
    if (!next || !submit(sid, next.text, next.attachments)) return
    update(sid, prev => ({ ...prev, messageQueue: prev.messageQueue.slice(1) }))
  }

  function confirm(sid: string, approved: boolean) {
    const request = session(sid)?.confirmRequest
    if (!request || request.status === 'sending' || request.status === 'timed-out') return
    if (Date.now() >= request.expiresAt) {
      update(sid, prev => ({ ...prev, confirmRequest: { ...request, status: 'timed-out' }, pendingConfirm: false }))
      return
    }
    const sent = wsPool.confirm(sid, request.runId, approved, request.id)
    update(sid, prev => ({
      ...prev, confirmRequest: { ...request, status: sent ? 'sending' : 'failed' },
      recoveryNotice: sent ? '确认已发送，正在等待服务端回执。' : '确认未发送，请恢复连接后重试。',
    }))
  }

  function connect(sid: string) {
    if (subscriptions.has(sid)) return
    const restored = session(sid)?.pendingSubmission
    if (restored) pending.set(sid, restored)
    subscriptions.set(sid, subscribeSession({
      sid, update, streams, recovery, current: () => session(sid), isActive: () => active() === sid,
      nextId: () => nextId(sid), pending: () => pending.get(sid), setPending: item => setPending(sid, item),
      send: item => send(sid, item), advanceQueue: () => processQueue(sid),
    }))
  }

  function dispose() {
    for (const timer of timers.values()) clearTimeout(timer)
    for (const unsubscribe of subscriptions.values()) unsubscribe()
    timers.clear()
    subscriptions.clear()
    pending.clear()
    streams.dispose()
    recovery.dispose()
  }

  return {
    connect, dispose, nextId, submit, cancel, retrySubmission, queue, processQueue, confirm,
    flush: streams.flush, reset: streams.reset, refresh: recovery.refresh, retrySave: recovery.retrySave,
  }
}
