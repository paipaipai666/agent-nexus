import { api } from '../../services/api'
import { parseRecovery, saveRecoveryCopy, type RunRecovery } from '../../services/recovery'
import { commitStep, type SessionState, type UpdateSession } from './sessionState'
import type { SessionStreams } from './sessionStreams'
import { settleTools } from './sessionTools'

interface RecoveryOptions {
  update: UpdateSession
  session: (sid: string) => SessionState | null
  pendingId: (sid: string) => string | undefined
  clearPending: (sid: string) => void
  streams: SessionStreams
}

interface Completion {
  run_id?: string
  session_id?: string
  recovery?: unknown
  persisted?: boolean
  save_error?: string
  execution_active?: boolean
}

function reconcileAnswer(state: SessionState, recovery: RunRecovery, timestamp: Date) {
  const next = commitStep(state, { answerContent: recovery.answer || undefined })
  const { answer, run_id: runId } = recovery
  const messages = settleTools(next.messages, runId, recovery.status === 'finished' ? 'done' : 'error')
  if (answer) {
    const index = messages.findIndex(m => m.role === 'assistant' && m.runId === runId)
    if (index >= 0) messages[index] = { ...messages[index], content: answer }
    else {
      let lastUser = messages.length - 1
      while (lastUser >= 0 && messages[lastUser].role !== 'user') lastUser--
      const fromHistory = messages.slice(lastUser + 1).some(m => m.role === 'assistant' && !m.runId && m.content === answer)
      if (!fromHistory) messages.push({ id: `recovered-${runId}`, runId, role: 'assistant', content: answer, timestamp })
    }
  }
  return { ...next, messages }
}

export function createSessionRecovery({ update, session, pendingId, clearPending, streams }: RecoveryOptions) {
  const generations = new Map<string, number>()
  const recovered = new Map<string, string>()
  const replays = new Map<string, string>()
  const outcomes = new Map<string, RunRecovery>()

  function invalidate(sid: string) {
    const generation = (generations.get(sid) ?? 0) + 1
    generations.set(sid, generation)
    return generation
  }

  function remember(sid: string, recovery: RunRecovery) {
    outcomes.set(sid, recovery)
    try { saveRecoveryCopy(recovery) } catch { return '无法保存本地副本，请复制当前结果并检查磁盘空间。' }
    return recovery.timeline_error ? '事件记录不完整，断线回放可能缺少部分内容。' : null
  }

  function apply(sid: string, recovery: RunRecovery, reconcile = false, submissionId?: string) {
    if (recovery.session_id !== sid) throw new Error('任务恢复信息属于其他会话')
    invalidate(sid)
    const recoveryNotice = remember(sid, recovery)
    const active = recovery.execution_active
    if (reconcile && !active) {
      if (recovery.answer) recovered.set(sid, recovery.run_id)
      streams.finish(sid)
    }
    const timestamp = new Date()
    update(sid, prev => {
      const fromDisk = submissionId && recovery.persisted && !prev.messages.some(m => m.clientMessageId === submissionId)
      const next = reconcile && !active && !fromDisk ? reconcileAnswer(prev, recovery, timestamp) : prev
      return {
        ...next, recovery, recoveryNotice, isRunning: active, currentRunId: active ? recovery.run_id : null,
        stopState: active ? prev.stopState : 'idle', confirmRequest: active ? prev.confirmRequest : null,
        pendingConfirm: active && prev.pendingConfirm,
      }
    })
  }

  async function refresh(sid: string) {
    const generation = invalidate(sid)
    const id = pendingId(sid)
    const current = () => generations.get(sid) === generation && pendingId(sid) === id
    try {
      if (id) {
        const receipt = await api.getSubmissionReceipt(sid, id)
        if (!current()) return
        apply(sid, parseRecovery(receipt.recovery), true, id)
        clearPending(sid)
        return
      }
      const result = await api.getSessionRecovery(sid)
      if (!current() || result.recovery == null) return
      const recovery = parseRecovery(result.recovery)
      const active = session(sid)
      if (active?.currentRunId && active.currentRunId !== recovery.run_id) return
      apply(sid, recovery, !recovery.persisted || active?.currentRunId === recovery.run_id || !!active?.step)
    } catch (error) {
      if (current()) update(sid, prev => ({ ...prev, recoveryNotice: error instanceof Error ? error.message : '任务状态查询失败，请重试' }))
    }
  }

  async function retrySave(sid: string) {
    const runId = session(sid)?.recovery?.run_id
    if (!runId) return
    const generation = invalidate(sid)
    try {
      const result = await api.retryRunSave(runId)
      if (generations.get(sid) !== generation) return
      const recovery = parseRecovery(result)
      if (recovery.run_id !== runId) throw new Error('保存回执与当前任务不匹配')
      apply(sid, recovery)
    } catch (error) {
      if (generations.get(sid) === generation) update(sid, prev => ({ ...prev, recoveryNotice: error instanceof Error ? error.message : '重试保存失败，请复制结果' }))
    }
  }

  function complete(sid: string, data: Completion, run?: string | null) {
    if (data.recovery) {
      if (!run || data.run_id !== run || data.session_id !== sid || replays.get(sid) === run || pendingId(sid)) return false
      const replay = parseRecovery(data.recovery)
      if (replay.session_id !== sid || replay.run_id !== run || replay.execution_active) return false
      replays.set(sid, run)
      apply(sid, replay, true)
    }
    invalidate(sid)
    const previous = outcomes.get(sid) ?? session(sid)?.recovery
    if (previous && (!data.run_id || previous.run_id === data.run_id)) {
      const persisted = typeof data.persisted === 'boolean' ? data.persisted : previous.persisted
      const recovery = { ...previous, persisted, save_error: persisted ? '' : data.save_error || previous.save_error, execution_active: data.execution_active === true }
      const notice = remember(sid, recovery)
      update(sid, prev => ({ ...prev, recovery, recoveryNotice: notice ?? prev.recoveryNotice }))
    }
    return true
  }

  function saveFailed(sid: string, data: Completion) {
    const previous = outcomes.get(sid) ?? session(sid)?.recovery
    if (data.run_id && previous && previous.run_id !== data.run_id) return
    invalidate(sid)
    const recovery = previous ? { ...previous, persisted: false, save_error: data.save_error || '结果尚未保存', execution_active: false } : null
    const notice = recovery && remember(sid, recovery)
    update(sid, prev => ({ ...prev, recovery, recoveryNotice: notice ?? prev.recoveryNotice, isRunning: false, currentRunId: null, confirmRequest: null, pendingConfirm: false }))
  }

  return {
    apply, refresh, retrySave, complete, saveFailed,
    begin(sid: string) { invalidate(sid); outcomes.delete(sid) },
    hasAnswer(sid: string, run?: string) { return !!run && recovered.get(sid) === run },
    dispose() { generations.clear(); outcomes.clear(); recovered.clear(); replays.clear() },
  }
}

export type SessionRecovery = ReturnType<typeof createSessionRecovery>
