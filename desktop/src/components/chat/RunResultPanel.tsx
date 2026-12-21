import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, type TimelineEvent } from '../../services/api'
import { collectRunEvidence, runTimelinePath, type RunEvidence } from '../../services/runEvidence'
import { useSession } from '../session/SessionManager'

type EvidenceState = { kind: 'loading' | 'error' } | { kind: 'ready'; evidence: RunEvidence }

export default function RunResultPanel({ sessionId }: { sessionId: string | null | undefined }) {
  const { recovery, isRunning } = useSession()
  if (!sessionId || recovery?.session_id !== sessionId || recovery.status !== 'finished' || recovery.execution_active || isRunning) return null
  return <FinishedRunResult key={`${sessionId}:${recovery.run_id}`} sessionId={sessionId} runId={recovery.run_id} />
}

function FinishedRunResult({ sessionId, runId }: { sessionId: string; runId: string }) {
  const [state, setState] = useState<EvidenceState>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let cancelled = false
    async function load() {
      const events: TimelineEvent[] = []
      let cursor = 0
      try {
        while (!cancelled) {
          const page = await api.getSessionEvents(sessionId, cursor, 'main', 'timeline', runId)
          if (cancelled) return
          if (page.session_id !== sessionId) throw new Error('执行记录属于其他会话')
          events.push(...page.events)
          if (!(page.has_more ?? page.count >= 2000)) break
          if (page.last_id <= cursor) throw new Error('无法继续读取执行记录')
          cursor = page.last_id
        }
        if (!cancelled) setState({ kind: 'ready', evidence: collectRunEvidence(events, runId) })
      } catch {
        if (!cancelled) setState({ kind: 'error' })
      }
    }
    void load()
    return () => { cancelled = true }
  }, [sessionId, runId, attempt])

  const groups = state.kind === 'ready' ? [
    { label: '记录的文件写入', entries: state.evidence.writes },
    { label: '命令记录', entries: state.evidence.commands },
    { label: '失败的操作', entries: state.evidence.failures },
  ].filter(group => group.entries.length > 0) : []

  return (
    <section aria-label="本次任务结果" className="max-w-3xl mx-auto px-6 py-3 text-sm">
      <div className="space-y-2 rounded-lg p-3" style={{ background: 'var(--surface-2)', color: 'var(--fg-secondary)' }}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="font-medium" style={{ color: 'var(--fg)' }}>本次任务结果</h2>
          <Link className="btn-ghost text-xs" to={runTimelinePath(sessionId, runId)}>查看本次执行记录</Link>
        </div>
        {state.kind === 'loading' && <p role="status">正在读取本次执行记录…</p>}
        {state.kind === 'error' && <div className="flex flex-wrap items-center gap-2">
          <p role="alert">执行记录暂时无法读取。</p>
          <button type="button" className="btn-ghost text-xs" onClick={() => { setState({ kind: 'loading' }); setAttempt(value => value + 1) }}>重试读取</button>
        </div>}
        {state.kind === 'ready' && groups.length === 0 && <p>本次没有可用于核对的文件写入、命令或失败记录。</p>}
        {groups.map(group => (
          <div key={group.label}>
            <h3 className="text-xs font-medium">{group.label}</h3>
            <ul className="max-h-40 overflow-y-auto">
              {group.entries.map(entry => <li key={entry.eventId} className="flex flex-wrap items-baseline gap-x-2 py-1">
                <Link to={runTimelinePath(sessionId, runId, entry.eventId)} className="min-w-0 break-all underline underline-offset-2">{entry.label}</Link>
                {entry.exitCode !== undefined && <span className="text-xs">退出码 {entry.exitCode}</span>}
              </li>)}
            </ul>
          </div>
        ))}
      </div>
    </section>
  )
}
