import { useState, useEffect, useMemo, useRef } from 'react'
import TimelineOverview from '../components/TimelineOverview'
import { compactStreams, toolFailed, type TimelineMode } from '../services/timeline'
import { useParams, useNavigate, useSearchParams } from 'react-router-dom'
import {
  Brain, Wrench, MessageSquare, Flag, Play, AlertTriangle, Shield,
  Circle, GitBranch, Clock, Database, RefreshCw, ArrowLeft, Cpu,
  ListTodo, Workflow, Sparkles, Type, Minimize2,
} from 'lucide-react'
import { api, type TimelineEvent } from '../services/api'

const POLL_MS = 1500

const NODE_STYLE: Record<string, { icon: typeof Circle; color: string; label: string }> = {
  thinking: { icon: Brain, color: 'var(--accent)', label: 'Thought' },
  tool_start: { icon: Wrench, color: 'var(--amber)', label: 'Tool call' },
  tool_done: { icon: Wrench, color: 'var(--green)', label: 'Tool result' },
  message_delta: { icon: MessageSquare, color: 'var(--blue)', label: 'Answer' },
  run_started: { icon: Play, color: 'var(--fg-muted)', label: 'Run started' },
  run_finished: { icon: Flag, color: 'var(--green)', label: 'Run finished' },
  run_interrupted: { icon: Flag, color: 'var(--red)', label: 'Run interrupted' },
  run_persisted: { icon: Flag, color: 'var(--fg-faint)', label: 'Run persisted' },
  error: { icon: AlertTriangle, color: 'var(--red)', label: 'Error' },
  confirm_request: { icon: Shield, color: 'var(--amber)', label: 'Confirm required' },
  turn_journal: { icon: Brain, color: 'var(--accent)', label: 'Journal' },
  token_summary: { icon: Type, color: 'var(--fg-faint)', label: 'Stream' },
  todo_change: { icon: ListTodo, color: 'var(--amber)', label: 'Todo' },
  workflow_step: { icon: Workflow, color: 'var(--cyan)', label: 'Workflow' },
  skill_auto_selected: { icon: Sparkles, color: 'var(--cyan)', label: '技能注入' },
  skill_recommended: { icon: Sparkles, color: 'var(--cyan)', label: '技能推荐' },
  skill_loaded: { icon: Sparkles, color: 'var(--cyan)', label: '按需加载' },
  subagent_retry: { icon: RefreshCw, color: 'var(--amber)', label: 'Retry' },
}

const RUN_STATUS_STYLE: Record<string, { color: string; label: string } | undefined> = {
  blocked: { color: 'var(--red)', label: '任务受阻' },
  partial: { color: 'var(--amber)', label: '部分完成' },
  failed: { color: 'var(--red)', label: 'Run failed' },
  interrupted: { color: 'var(--red)', label: 'Run interrupted' },
  empty_answer: { color: 'var(--amber)', label: 'Run finished (no answer)' },
}

const HIDDEN_JOURNAL: Record<string, true> = {
  START: true, TOOLS_DONE: true, ROUND_READY: true, ANSWER_READY: true, ABORT: true,
}

function nodeMeta(e: TimelineEvent): { icon: typeof Circle; color: string; label: string } {
  if (toolFailed(e)) return { icon: AlertTriangle, color: 'var(--red)', label: '工具失败' }
  if (e.event_type === 'turn_journal') {
    const inner = String(e.payload.event || '')
    if (inner === 'ANSWER_THOUGHT') return { icon: Brain, color: 'var(--accent)', label: 'Thought (answer)' }
    if (inner === 'TOOLS_REQUESTED') return { icon: Brain, color: 'var(--accent)', label: 'Thought' }
    if (inner === 'FAULT') return { icon: AlertTriangle, color: 'var(--red)', label: 'Fault' }
    if (inner === 'LOOP_WARNING') return { icon: AlertTriangle, color: 'var(--amber)', label: 'Loop warning' }
    if (inner === 'BUDGET_REMINDER') return { icon: AlertTriangle, color: 'var(--amber)', label: 'Budget reminder' }
    if (inner === 'ANSWER_VETOED') return { icon: Shield, color: 'var(--amber)', label: 'Answer vetoed' }
    if (inner === 'LLM_CALL') {
      return e.payload.error
        ? { icon: Cpu, color: 'var(--red)', label: 'LLM call (error)' }
        : { icon: Cpu, color: 'var(--blue)', label: 'LLM call' }
    }
    if (inner === 'DRIFT_SIGNAL') {
      return e.payload.severity === 'critical'
        ? { icon: AlertTriangle, color: 'var(--red)', label: 'Drift (critical)' }
        : { icon: AlertTriangle, color: 'var(--amber)', label: 'Drift' }
    }
    if (inner === 'COMPACTION') return { icon: Minimize2, color: 'var(--purple)', label: 'Compaction' }
    if (inner === 'MEMORY_REFRESH') return { icon: Database, color: 'var(--fg-muted)', label: 'Memory' }
    return { icon: Circle, color: 'var(--fg-faint)', label: inner || 'Journal' }
  }
  if (e.event_type === 'run_finished') {
    const s = RUN_STATUS_STYLE[String(e.payload.status)] || { color: 'var(--green)', label: 'Run finished' }
    return { icon: Flag, color: s.color, label: s.label }
  }
  return NODE_STYLE[e.event_type] || { icon: Circle, color: 'var(--fg-faint)', label: e.event_type }
}

function nodeDetail(e: TimelineEvent): string {
  const p = e.payload
  const join = (parts: unknown[]) => parts.filter(Boolean).join(' · ')
  switch (e.event_type) {
    case 'turn_journal':
      if (p.event === 'LLM_CALL') {
        return join([
          p.model,
          p.latency_ms ? `${String(p.latency_ms)}ms` : '',
          p.input_tokens || p.output_tokens ? `in ${String(p.input_tokens || 0)}/out ${String(p.output_tokens || 0)}` : '',
          p.cache_hit_tokens ? `cache ${String(p.cache_hit_tokens)}` : '',
          p.strategy && p.strategy !== 'NATIVE_TOOLS' ? String(p.strategy) : '',
          p.error,
        ])
      }
      if (p.event === 'DRIFT_SIGNAL') return join([p.signal_type, p.detail])
      if (p.event === 'COMPACTION') {
        return join([
          p.phase,
          p.tokens_before !== undefined ? `${String(p.tokens_before)}→${String(p.tokens_after ?? '?')} tok` : '',
          p.drained, p.path,
        ])
      }
      if (p.event === 'MEMORY_REFRESH') return join([p.phase, p.chars !== undefined ? `${String(p.chars)} chars` : '', p.preview])
      return join([p.thought, p.detail, p.reason,
          p.warn_count !== undefined ? `warning #${String(p.warn_count)}` : ''])
    case 'tool_start':
      return `${p.name} ${JSON.stringify(p.arguments || {})}`
    case 'tool_done':
      return join([
        p.name,
        typeof p.result === 'string' ? p.result : '',
        p.duration_ms ? `${String(p.duration_ms)}ms` : '',
        p.risk_level ? `risk:${String(p.risk_level)}` : '',
      ])
    case 'message_delta':
      return String(p.text || '').slice(0, 200)
    case 'run_finished':
      return join([p.status ? `status=${String(p.status)}` : '', p.error, p.reason, p.detail])
    case 'token_summary':
      return join([
        p.content_chars ? `content ${String(p.content_chars)} chars` : '',
        p.reasoning_chars ? `reasoning ${String(p.reasoning_chars)} chars` : '',
      ])
    case 'todo_change':
      return join([`${p.action === 'add' ? '+' : '→'} [${String(p.status)}]`, p.description])
    case 'workflow_step':
      return join([p.summary, p.status && `status=${String(p.status)}`])
    case 'skill_recommended':
    case 'skill_loaded':
    case 'skill_auto_selected':
      return join([p.skill, p.source && `via ${String(p.source)}`, p.reason])
    case 'subagent_retry':
      return String(p.reason || '')
    default:
      return Object.keys(p).length ? JSON.stringify(p) : ''
  }
}

function toolResultDetails(result: unknown): string {
  if (typeof result === 'string') return result
  if (result && typeof result === 'object') {
    if ('patch' in result && typeof result.patch === 'string' && result.patch) return result.patch
    if ('preview' in result && result.preview && typeof result.preview === 'object'
      && 'text' in result.preview && typeof result.preview.text === 'string' && result.preview.text) return result.preview.text
    if ('message' in result && typeof result.message === 'string') return result.message
  }
  return result == null ? '' : JSON.stringify(result, null, 2)
}

export default function TimelinePage() {
  const { sessionId, subagentId } = useParams<{ sessionId: string; subagentId: string }>()
  const agentId = subagentId || 'main'
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const runFilter = searchParams.get('run')
  const targetEventId = runFilter ? searchParams.get('event') : null
  const targetEventRef = useRef<HTMLButtonElement>(null)
  const [mode, setMode] = useState<TimelineMode>(targetEventId ? 'details' : 'overview')
  const raw = mode === 'raw'
  const [events, setEvents] = useState<TimelineEvent[]>([])
  const [selected, setSelected] = useState<TimelineEvent | null>(null)
  const [ctx, setCtx] = useState<Awaited<ReturnType<typeof api.getContextSnapshot>> | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [contextStatus, setContextStatus] = useState<'idle' | 'loading' | 'unavailable'>('idle')

  useEffect(() => { setMode(targetEventId ? 'details' : 'overview') }, [sessionId, agentId, targetEventId, runFilter])

  useEffect(() => {
    setEvents([]); setSelected(null); setCtx(null); setError(''); setLoading(true)
    if (!sessionId) return
    const sid = sessionId
    let cancelled = false
    let cursor = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    async function load() {
      let delay = POLL_MS
      try {
        const { events: rows, last_id, count, has_more } = await (raw
          ? api.getSessionEvents(sid, cursor, agentId, 'raw', runFilter ?? undefined)
          : runFilter ? api.getSessionEvents(sid, cursor, agentId, 'timeline', runFilter)
          : api.getSessionEvents(sid, cursor, agentId))
        if (cancelled) return
        const scopedRows = runFilter ? rows.filter(event => event.run_id === runFilter) : rows
        if (scopedRows.length) setEvents(prev => [...prev, ...scopedRows])
        const target = scopedRows.find(event => String(event.id) === targetEventId || (targetEventId && event.event_type === 'token_summary' && Number(event.payload.first_id) <= Number(targetEventId) && event.id >= Number(targetEventId)))
        if (target) setSelected(target)
        if ((has_more ?? count === 2000) && last_id > cursor) delay = 0
        cursor = Math.max(cursor, last_id)
        setError('')
      } catch {
        if (cancelled) return
        setError('Unable to load timeline events. Retry with Reload.')
      }
      if (!cancelled) {
        setLoading(false)
        timer = setTimeout(load, delay)
      }
    }
    void load()
    return () => { cancelled = true; clearTimeout(timer) }
  }, [sessionId, agentId, runFilter, targetEventId, reload, raw])

  useEffect(() => {
    if (selected && String(selected.id) === targetEventId) {
      targetEventRef.current?.scrollIntoView?.({ block: 'center' })
    }
  }, [selected, targetEventId])

  useEffect(() => {
    setCtx(null)
    setContextStatus('idle')
    if (!selected || !sessionId || selected.step_id <= 0) return
    let cancelled = false
    setContextStatus('loading')
    api.getContextSnapshot(sessionId, selected.run_id, selected.step_id, agentId)
      .then(snap => {
        if (cancelled) return
        if (snap?.session_id !== sessionId || snap.run_id !== selected.run_id || snap.step_id !== selected.step_id
          || !Array.isArray(snap.messages) || typeof snap.char_count !== 'number') {
          setContextStatus('unavailable')
          return
        }
        setCtx(snap)
        setContextStatus('idle')
      })
      .catch(() => { if (!cancelled) setContextStatus('unavailable') })
    return () => { cancelled = true }
  }, [selected, sessionId, agentId])

  const name = events.find(e => e.event_type === 'run_started' && typeof e.payload.name === 'string')?.payload.name
  const title = subagentId ? `${typeof name === 'string' ? name : subagentId} Timeline` : 'Timeline'
  const selectedToolResult = selected?.event_type === 'tool_done' ? toolResultDetails(selected.payload.result) : ''

  const visible = useMemo(() => raw ? events : compactStreams(events.filter(e =>
    (!runFilter || e.run_id === runFilter) && (e.event_type !== 'turn_journal'
      || (String(e.payload.event) !== '' && !HIDDEN_JOURNAL[String(e.payload.event)]))
  )), [events, raw, runFilter])
  const selectedRows = selected ? visible.filter(e => e.run_id === selected.run_id && e.step_id === selected.step_id) : []
  const runs = new Map<string, TimelineEvent[]>()
  for (const e of visible) {
    if (!runs.has(e.run_id)) runs.set(e.run_id, [])
    runs.get(e.run_id)!.push(e)
  }

  const roleColor: Record<string, string> = {
    system: 'var(--fg-faint)', user: 'var(--blue)',
    assistant: 'var(--accent)', tool: 'var(--green)',
  }

  return (
    <div className="flex-1 flex flex-col overflow-hidden">
      <div className="px-6 py-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between" style={{ borderBottom: '1px solid var(--border)' }}>
        <div className="min-w-0">
          <h1 className="text-lg font-semibold break-words" style={{ color: 'var(--fg)' }}>{title}</h1>
          <nav aria-label="展示方式" className="tl-modes">
            {(['overview', 'details', 'raw'] as const).map((id, index) => <button key={id} aria-pressed={mode === id} onClick={() => { setSelected(null); setMode(id) }}>{['运行概览', '执行详情', '原始事件'][index]}</button>)}
          </nav>
        </div>
        <div className="flex flex-wrap items-center gap-2 shrink-0">
          <button
            onClick={() => navigate(sessionId
              ? subagentId ? `/chat/${sessionId}/subagent/${subagentId}` : `/chat/${sessionId}`
              : '/')}
            className="flex items-center gap-1.5 px-2 py-1.5 rounded text-xs whitespace-nowrap transition-colors hover:opacity-70"
            style={{ color: 'var(--fg-muted)', border: '1px solid var(--border)' }}
          >
            <ArrowLeft size={12} />
            {subagentId ? 'Back to Subagent' : 'Back to Chat'}
          </button>
          <span className="text-[10px] font-mono px-1.5 py-1 rounded" style={{ color: 'var(--fg-faint)', background: 'var(--surface-2)' }}>
            {subagentId ?? sessionId ?? 'no session'}
          </span>
          {runFilter && <button className="btn-ghost text-xs" onClick={() => {
            const next = new URLSearchParams(searchParams)
            next.delete('run')
            next.delete('event')
            setSearchParams(next)
          }}>查看全部运行</button>}
          <button
            onClick={() => setReload(value => value + 1)}
            className="p-1.5 rounded hover:opacity-70"
            style={{ color: 'var(--fg-muted)' }}
            title="Reload"
          >
            <RefreshCw size={14} />
          </button>
        </div>
      </div>

      {error && <p role="alert" className="px-6 py-2 text-xs" style={{ color: 'var(--red)' }}>{error}</p>}
      <div className="flex-1 flex flex-col md:flex-row overflow-hidden">
        <div className="flex-1 min-h-0 min-w-0 overflow-y-auto px-4 py-4">
          {!sessionId ? (
            <div className="flex flex-col items-center justify-center py-12 gap-3">
              <GitBranch size={32} style={{ color: 'var(--fg-faint)' }} />
              <p className="text-sm" style={{ color: 'var(--fg-muted)' }}>No session selected.</p>
            </div>
          ) : loading ? (
            <p role="status" className="py-12 text-sm" style={{ color: 'var(--fg-muted)' }}>Loading timeline…</p>
          ) : visible.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-12 gap-3">
              <GitBranch size={32} style={{ color: 'var(--fg-faint)' }} />
              <p className="text-sm" style={{ color: 'var(--fg-muted)' }}>
                {runFilter ? '这次运行没有可用的执行记录。' : subagentId ? 'No runtime events recorded for this subagent yet.' : 'No events recorded yet. Send a message in Chat first.'}
              </p>
            </div>
          ) : (
            [...runs.entries()].reverse().map(([runId, runEvents]) => mode === 'overview' ? (
              <TimelineOverview key={runId} session={sessionId} events={runEvents} selected={selected} select={e => setSelected(selected?.id === e.id ? null : e)} />
            ) : (
              <div key={runId} className="mb-6">
                <div className="flex items-center gap-2 mb-2 sticky top-0 py-1" style={{ background: 'var(--surface-1, transparent)' }}>
                  <GitBranch size={12} style={{ color: 'var(--fg-faint)' }} />
                  <span className="text-[10px] font-mono uppercase tracking-wider" style={{ color: 'var(--fg-faint)' }}>
                    run {runId.slice(-8)}
                  </span>
                  <span className="text-[10px]" style={{ color: 'var(--fg-faint)' }}>{runEvents.length} events</span>
                </div>
                <div className="relative ml-2">
                  <div className="absolute left-[7px] top-1 bottom-1 w-px" style={{ background: 'var(--border)' }} />
                  {runEvents.map((e, i) => {
                    const meta = nodeMeta(e)
                    const Icon = meta.icon
                    const isSel = selected?.id === e.id
                    const prevStep = i > 0 ? runEvents[i - 1].step_id : -1
                    return (
                      <div key={e.id}>
                        {e.step_id > 0 && e.step_id !== prevStep && (
                          <div className="ml-6 mt-3 mb-1 text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--fg-muted)' }}>
                            Step {e.step_id}
                          </div>
                        )}
                        <button
                          ref={String(e.id) === targetEventId ? targetEventRef : undefined}
                          aria-pressed={isSel}
                          onClick={() => setSelected(isSel ? null : e)}
                          className="relative flex items-start gap-3 w-full text-left py-1.5 px-1 rounded"
                          style={isSel ? { background: 'var(--surface-3)' } : undefined}
                        >
                          <span
                            className="relative z-10 mt-0.5 w-[15px] h-[15px] rounded-full flex items-center justify-center shrink-0"
                            style={{ background: 'var(--surface-2)', border: `2px solid ${meta.color}` }}
                          >
                            <Icon size={8} style={{ color: meta.color }} />
                          </span>
                          <span className="flex-1 min-w-0">
                            <span className="flex items-baseline gap-2">
                              <span className="text-xs font-medium" style={{ color: meta.color }}>{meta.label}</span>
                              <span className="text-[10px] shrink-0" style={{ color: 'var(--fg-faint)' }}>
                                <Clock size={8} className="inline mr-0.5 -mt-0.5" />{new Date(e.ts * 1000).toLocaleTimeString()}
                              </span>
                            </span>
                            {nodeDetail(e) && (
                              <span className="block text-[11px] font-mono truncate" style={{ color: 'var(--fg-muted)' }}>
                                {nodeDetail(e)}
                              </span>
                            )}
                          </span>
                        </button>
                      </div>
                    )
                  })}
                </div>
              </div>
            ))
          )}
        </div>

        {(selected || mode !== 'overview') && <div
          className="w-full md:w-[38%] md:min-w-[280px] max-h-[45%] md:max-h-none shrink-0 overflow-y-auto px-4 py-4"
          style={{ borderLeft: '1px solid var(--border)' }}
        >
          {selected && <section className="mb-4" aria-label="步骤详情">
            <div className="flex items-center justify-between mb-2"><b className="text-sm">{selected.step_id ? `步骤 ${selected.step_id}` : '运行详情'}</b><button className="btn-ghost text-xs" onClick={() => setSelected(null)}>关闭</button></div>
            {mode === 'overview' && selectedRows.map(row => <button className="block w-full text-left p-2 text-xs rounded-lg" key={row.id} aria-pressed={selected.id === row.id}
              style={{ background: selected.id === row.id ? 'var(--surface-2)' : undefined }} onClick={() => setSelected(row)}>
              <span style={{ color: nodeMeta(row).color }}>{nodeMeta(row).label}</span><span className="block truncate">{nodeDetail(row)}</span>
            </button>)}
            <details className="mt-2 text-xs"><summary className="cursor-pointer">事件数据</summary><pre className="whitespace-pre-wrap break-words">{JSON.stringify(selected.payload, null, 2)}</pre></details>
          </section>}
          {selectedToolResult && <section aria-label="工具结果" className="mb-4">
            <h2 className="text-sm font-semibold mb-2">工具结果</h2>
            <pre className="rounded p-2 whitespace-pre-wrap break-words text-xs" style={{ background: 'var(--surface-2)' }}>{selectedToolResult}</pre>
          </section>}
          {ctx ? (
            <>
              <div className="flex items-center gap-2 mb-1">
                <Database size={12} style={{ color: 'var(--accent)' }} />
                <span className="text-xs font-semibold" style={{ color: 'var(--fg)' }}>
                  Context @ step {ctx.step_id}
                </span>
              </div>
              <p className="text-[10px] mb-3 font-mono" style={{ color: 'var(--fg-faint)' }}>
                run {ctx.run_id.slice(-8)} · {ctx.message_count} messages · {ctx.char_count.toLocaleString()} chars (~{Math.round(ctx.char_count / 4).toLocaleString()} tokens)
              </p>
              <div className="space-y-2">
                {ctx.messages.map((m, i) => (
                  <div key={i} className="p-2 rounded" style={{ background: 'var(--surface-2)' }}>
                    <span
                      className="text-[9px] font-semibold uppercase tracking-wider"
                      style={{ color: roleColor[m.role] || 'var(--fg-faint)' }}
                    >
                      {m.role}
                    </span>
                    <pre className="text-[11px] whitespace-pre-wrap break-words mt-1" style={{ color: 'var(--fg)', fontFamily: 'inherit' }}>
                      {m.content || JSON.stringify(m)}
                    </pre>
                  </div>
                ))}
              </div>
            </>
          ) : (!selectedToolResult || contextStatus !== 'idle') && (
            <div className="flex flex-col items-center justify-center h-full gap-2">
              <Database size={24} style={{ color: 'var(--fg-faint)' }} />
              <p className="text-xs text-center px-4" style={{ color: 'var(--fg-muted)' }}>
                {contextStatus === 'loading' ? 'Loading model context…'
                  : contextStatus === 'unavailable' ? 'No context snapshot is available for this step. Older subagent runs may not have recorded one.'
                  : selected && selected.step_id <= 0
                  ? 'This event has no model call attached (run-level event).'
                  : 'Click a timeline node to see the exact context sent to the model at that step.'}
              </p>
            </div>
          )}
        </div>}
      </div>
    </div>
  )
}
