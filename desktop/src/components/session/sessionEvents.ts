import { useCollaborationStore } from '../../services/collaborationStore'
import { parseRecovery, type PendingSubmission } from '../../services/recovery'
import { parseSubagentEvent } from '../../services/subagentWorkspace'
import { wsPool } from '../../services/ws'
import { subscribeConfirmations } from './sessionConfirmations'
import type { SessionRecovery } from './sessionRecovery'
import { commitStep, type Message, type SessionState, type SubagentMeta, type UpdateSession } from './sessionState'
import type { SessionStreams } from './sessionStreams'
import { finishTool, settleTools, startTool } from './sessionTools'

interface SessionChannel {
  sid: string
  update: UpdateSession
  current: () => SessionState | null
  nextId: () => number
  isActive: () => boolean
  pending: () => PendingSubmission | undefined
  setPending: (submission: PendingSubmission | null) => void
  send: (submission: PendingSubmission) => void
  advanceQueue: () => void
  streams: SessionStreams
  recovery: SessionRecovery
}

function subscribeConnection({ sid, update, pending, send, setPending, recovery, nextId, isActive }: SessionChannel) {
  return [
    wsPool.on(sid, 'connected', () => {
      update(sid, prev => ({ ...prev, connectionState: 'connected' }))
      const submission = pending()
      if (submission?.phase === 'waiting_connection') send(submission)
      else void recovery.refresh(sid)
    }),
    wsPool.on(sid, 'disconnected', () => {
      update(sid, prev => ({ ...prev, connectionState: 'disconnected', recoveryNotice: prev.isRunning ? '连接已断开，服务端将停止任务。重连后请查询已完成的工作。' : prev.recoveryNotice }))
    }),
    wsPool.on(sid, 'connection_error', data => update(sid, prev => ({ ...prev, connectionState: 'disconnected', recoveryNotice: data.message }))),
    wsPool.on(sid, 'submission_rejected', data => {
      const submission = pending()
      const message = typeof data.message === 'string' && data.message ? data.message : '提交未被接收，原文和附件已保留'
      const code = typeof data.code === 'string' ? data.code : ''
      if (submission && (!data.client_message_id || submission.id === data.client_message_id)) {
        setPending({ ...submission, phase: 'rejected', message, ...(code ? { code } : {}) })
        return
      }
      const item: Message = { id: `e-${nextId()}`, role: 'system', content: message, timestamp: new Date() }
      const unread = Number(!isActive())
      update(sid, prev => ({ ...prev, messages: [...prev.messages, item], unreadCount: prev.unreadCount + unread }))
    }),
    wsPool.on(sid, 'message_ack', data => {
      const submission = pending()
      if (!submission || data.client_message_id !== submission.id || !data.recovery) return
      recovery.apply(sid, parseRecovery(data.recovery), true, submission.id)
      setPending(null)
    }),
    wsPool.on(sid, 'cancelled', data => {
      if (data.matched !== false && data.status !== 'not_running') void recovery.refresh(sid)
    }),
    wsPool.on(sid, 'run_started', data => {
      const submission = pending()
      if (submission && data.client_message_id && submission.id !== data.client_message_id) return
      if (submission) setPending(null)
      recovery.begin(sid)
      if (data.run_id) update(sid, prev => ({ ...prev, currentRunId: data.run_id, isRunning: true }))
      window.dispatchEvent(new Event('session-updated'))
    }),
  ]
}

function subscribeSubagents({ sid, update }: SessionChannel) {
  return wsPool.on(sid, 'subagent_event', data => {
    try { useCollaborationStore.getState().ingest(sid, [parseSubagentEvent(data)]) } catch { return }
    const id = data.subagent_id
    if (!id || data.kind === 'token' || data.kind === 'reasoning') return
    update(sid, prev => {
      const subagents = new Map(prev.subagents)
      const cur: SubagentMeta = subagents.get(id) ?? { id, name: data.name || id, role: data.role || '', task: data.task || '', status: 'thinking' }
      subagents.set(id, {
        ...cur, name: data.name || cur.name, role: data.role || cur.role,
        task: data.kind === 'started' ? (data.task || cur.task) : cur.task,
        status: data.status || cur.status, updatedAt: data.updated_at ?? cur.updatedAt,
        currentTool: data.kind === 'tool_call' ? data.tool_name : data.status === 'tool_calling' ? cur.currentTool : undefined,
      })
      return { ...prev, subagents }
    })
  })
}

function subscribeProgress({ sid, update, nextId }: SessionChannel) {
  function append(prefix: string, content: string) {
    const item: Message = { id: `${prefix}-${nextId()}`, role: 'system', content, timestamp: new Date() }
    update(sid, prev => ({ ...prev, step: { process: [...(prev.step?.process ?? []), item], answer: prev.step?.answer ?? null } }))
  }
  return [
    wsPool.on(sid, 'user_reaction', data => {
      if (!data?.emoji) return
      update(sid, prev => {
        let idx = prev.messages.length - 1
        while (idx >= 0 && prev.messages[idx].role !== 'user') idx--
        if (idx < 0) return prev
        const messages = [...prev.messages]
        messages[idx] = { ...messages[idx], reaction: { emoji: data.emoji, comment: data.comment || '' } }
        return { ...prev, messages }
      })
    }),
    wsPool.on(sid, 'skill_auto_selected', data => {
      const selected = ['auto', 'llm', 'deterministic'].includes(data.source || 'auto')
      append('sk', `${selected ? 'Auto skill' : 'Skill hint'}: ${data.skill || 'skill'}${data.reason ? ` — ${data.reason}` : ''}`)
    }),
    wsPool.on(sid, 'workflow_step', data => {
      const id = data.step_id ? `:${data.step_id}` : ''
      const summary = data.summary ? ` — ${data.summary}` : ''
      append('wf', `[${data.status === 'error' ? 'error' : 'run'}] ${data.step_type || 'step'}${id} ${data.status || ''}${summary}`)
    }),
  ]
}

function subscribeOutput({ sid, update, streams, nextId, recovery }: SessionChannel) {
  return [
    wsPool.on(sid, 'turn_journal', data => {
      if (data.event !== 'ANSWER_VETOED') return
      streams.reset(sid)
      update(sid, prev => prev.step ? { ...prev, step: { ...prev.step, answer: null } } : prev)
    }),
    wsPool.on(sid, 'thinking', data => streams.thought(sid, (data.content || '').trim(), false)),
    wsPool.on(sid, 'reasoning', data => streams.thought(sid, data.content, true)),
    wsPool.on(sid, 'token', data => {
      if (!recovery.hasAnswer(sid, data.run_id)) streams.token(sid, data, wsPool.getConnection(sid))
    }),
    wsPool.on(sid, 'reconnect_snapshot', data => {
      if (!recovery.hasAnswer(sid, data.run_id)) streams.snapshot(sid, data, wsPool.getConnection(sid))
    }),
    wsPool.on(sid, 'tool_call', data => {
      streams.reset(sid)
      const id = `tc-${nextId()}`
      const timestamp = new Date()
      update(sid, prev => startTool(prev, data, id, timestamp))
    }),
    wsPool.on(sid, 'tool_result', data => update(sid, prev => finishTool(prev, data))),
  ]
}

function subscribeCompletion({ sid, update, streams, recovery, isActive, nextId, advanceQueue }: SessionChannel) {
  let queued: ReturnType<typeof setTimeout> | undefined
  function fail(content: string, runId?: string) {
    streams.finish(sid)
    const item: Message = { id: `e-${nextId()}`, role: 'system', content, timestamp: new Date() }
    const unread = Number(!isActive())
    update(sid, prev => {
      const next = commitStep(prev)
      return {
        ...next, messages: [...settleTools(next.messages, runId, 'error'), item], isRunning: false,
        currentRunId: null, unreadCount: prev.unreadCount + unread,
      }
    })
  }
  return [
    () => clearTimeout(queued),
    wsPool.on(sid, 'answer', data => {
      if (recovery.hasAnswer(sid, data.run_id)) return
      if (data.status && data.session_id) recovery.apply(sid, parseRecovery(data))
      if (data.error && !(data.content || '').trim()) return fail(`Error: ${String(data.error).slice(0, 300)}`, data.run_id)
      streams.reset(sid)
      const active = data.execution_active === true
      const unread = Number(!isActive())
      const timestamp = new Date()
      const id = `a-${nextId()}`
      update(sid, prev => {
        const next = commitStep(prev, { answerContent: data.content })
        const messages = settleTools(next.messages, data.run_id, 'done')
        if (!prev.step?.answer && data.content) messages.push({ id, runId: data.run_id, role: 'assistant', content: data.content, timestamp })
        return {
          ...next, messages, isRunning: active, currentRunId: active ? data.run_id : null,
          stopState: active ? 'unknown' : 'idle', unreadCount: prev.unreadCount + unread,
        }
      })
    }),
    wsPool.on(sid, 'error', data => {
      if (data.status && data.session_id) recovery.apply(sid, parseRecovery(data))
      fail(data.message === 'cancelled' ? '⏹ Agent cancelled' : `Error: ${data.message}`, data.run_id)
    }),
    wsPool.on(sid, 'done', data => {
      if (!recovery.complete(sid, data, wsPool.getConnection(sid)?.runId)) return
      streams.finish(sid)
      const active = data.execution_active === true
      const unread = Number(!isActive())
      update(sid, prev => {
        const next = commitStep(prev)
        return {
          ...next, confirmRequest: null, pendingConfirm: false, messages: settleTools(next.messages, data.run_id, 'done'),
          isRunning: active, currentRunId: active ? data.run_id : null, stopState: active ? 'unknown' : 'idle',
          unreadCount: prev.unreadCount + unread,
        }
      })
      clearTimeout(queued)
      if (!active) queued = setTimeout(advanceQueue, 0)
    }),
    wsPool.on(sid, 'save_failed', data => recovery.saveFailed(sid, data)),
  ]
}

export function subscribeSession(channel: SessionChannel) {
  const { sid, update, nextId, current } = channel
  const unsubscribe = [
    ...subscribeConnection(channel), ...subscribeProgress(channel), ...subscribeOutput(channel), ...subscribeCompletion(channel),
    subscribeSubagents(channel), subscribeConfirmations(sid, update, nextId, current),
  ]
  if (!wsPool.hasConnection(sid)) wsPool.connect(sid)
  return () => {
    for (const stop of unsubscribe) stop()
    wsPool.disconnect(sid)
  }
}
