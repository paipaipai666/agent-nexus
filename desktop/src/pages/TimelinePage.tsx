import { useState, useEffect, useMemo, useRef } from 'react'
import { useParams, useNavigate, useSearchParams } from 'react-router-dom'
import {
  ArrowLeft, Brain, Circle, CircleAlert, Cpu, Database, Flag, GitBranch,
  Layers3, ListTodo, MessageSquareText, RefreshCw, Shield, Wrench, X,
} from 'lucide-react'
import TimelineOverview from '../components/TimelineOverview'
import { compactStreams, toolFailed, toolName, type TimelineMode } from '../services/timeline'
import { api, type TimelineEvent } from '../services/api'
import { toolResultText as resultText } from '../utils/toolDisplay'

const hiddenJournal = new Set(['START', 'TOOLS_DONE', 'ROUND_READY', 'ANSWER_READY', 'ABORT', ''])
const modes = { overview: '运行概览', details: '执行详情', raw: '原始事件' }
const names: Record<string, [typeof Circle, string]> = {
  thinking: [Brain, '思考'], tool_start: [Wrench, '调用工具'], tool_done: [Wrench, '工具结果'],
  message_delta: [MessageSquareText, '回复'], token_summary: [MessageSquareText, '流式摘要'],
  run_started: [Flag, '开始运行'], run_finished: [Flag, '运行结束'], run_interrupted: [CircleAlert, '运行中断'],
  run_persisted: [Database, '已保存'], error: [CircleAlert, '错误'], confirm_request: [Shield, '等待确认'],
  skill_auto_selected: [Layers3, '技能注入'], skill_loaded: [Layers3, '加载技能'], skill_recommended: [Layers3, '推荐技能'],
  subagent_retry: [RefreshCw, '子代理重试'], todo_change: [ListTodo, '待办变更'], workflow_step: [GitBranch, '工作流'],
  LLM_CALL: [Cpu, '模型调用'], ANSWER_VETOED: [Shield, '完成检查'], ANSWER_THOUGHT: [Brain, '回答思路'],
  TOOLS_REQUESTED: [Wrench, '请求工具'], LOOP_WARNING: [CircleAlert, '循环警告'], FAULT: [CircleAlert, '执行异常'],
  BUDGET_REMINDER: [CircleAlert, '预算提醒'], DRIFT_SIGNAL: [CircleAlert, '偏移提醒'],
  COMPACTION: [Database, '上下文压缩'], MEMORY_REFRESH: [Database, '记忆刷新'],
}

function description(event: TimelineEvent) {
  const p = event.payload
  const join = (...parts: unknown[]) => parts.filter(Boolean).join(' · ')
  if (p.event === 'LLM_CALL') return join(p.model, p.latency_ms && `${p.latency_ms} ms`, p.strategy, p.error)
  switch (event.event_type) {
    case 'tool_start': return join(toolName(event), JSON.stringify(p.arguments ?? {}))
    case 'tool_done': return join(toolName(event), resultText(p.result).slice(0, 140), p.duration_ms && `${p.duration_ms} ms`, p.risk_level)
    case 'token_summary': return join(`${p.chunks} 个片段`, `正文 ${p.content_chars} 字符`, p.reasoning_chars && `推理 ${p.reasoning_chars} 字符`)
    case 'run_finished': return join(p.status, p.reason, p.detail)
    case 'todo_change': return join(p.action, p.description, p.status)
    default: return join(p.skill, p.source, p.thought, p.reason, p.detail, p.summary, p.text, p.content) || JSON.stringify(p)
  }
}

function EventRow({ event, selected, select, targetRef, raw }: {
  event: TimelineEvent; selected: boolean; select: () => void; targetRef?: React.Ref<HTMLButtonElement>; raw: boolean
}) {
  const kind = event.event_type === 'turn_journal' ? String(event.payload.event) : event.event_type
  const failed = toolFailed(event)
  const [Icon, label] = names[kind] ?? [Circle, kind]
  const warning = failed || event.payload.error === true || ['error', 'FAULT', 'ANSWER_VETOED', 'run_interrupted'].includes(kind)
    || (kind === 'run_finished' && event.payload.status !== 'finished')
  return <button ref={targetRef} className={`tl-event${warning ? ' tl-warn' : ''}`} aria-pressed={selected} onClick={select}>
    <Icon size={16} /><span>{raw ? event.event_type : failed ? '工具失败' : label}</span>
    <span>{description(event)}</span><time>{new Date(event.ts * 1000).toLocaleTimeString('zh-CN')}</time>
  </button>
}

function Inspector({ selected, rows, session, agent, select }: {
  selected: TimelineEvent; rows: TimelineEvent[]; session: string; agent: string; select: (e: TimelineEvent | null) => void
}) {
  const [snapshot, setSnapshot] = useState<Awaited<ReturnType<typeof api.getContextSnapshot>> | null>()
  const { run_id: run, step_id: step } = selected
  const result = selected.event_type === 'tool_done' ? resultText(selected.payload.result) : ''
  useEffect(() => {
    if (step <= 0) return
    let cancelled = false
    api.getContextSnapshot(session, run, step, agent).then(snap => {
      if (cancelled) return
      setSnapshot(snap?.session_id === session && snap.run_id === run && snap.step_id === step
        && Array.isArray(snap.messages) && typeof snap.char_count === 'number' ? snap : null)
    }).catch(() => { if (!cancelled) setSnapshot(null) })
    return () => { cancelled = true }
  }, [session, agent, run, step])
  return <aside className="tl-inspector" aria-label="步骤详情">
    <header><b>{step > 0 ? `步骤 ${step}` : '运行详情'}</b><code>{run.slice(-8)}</code>
      <button className="btn-ghost ml-auto" aria-label="关闭详情" onClick={() => select(null)}><X size={16} /></button>
    </header>
    {result && <section aria-label="工具结果" className="mt-4">
      <h2 className="font-medium mb-2">工具结果 · {toolName(selected)}</h2>
      <pre className="whitespace-pre-wrap rounded-lg p-3 max-h-64 overflow-auto" style={{ background: 'var(--surface-2)' }}>{result}</pre>
    </section>}
    <details className="my-4 text-xs" key={selected.id}><summary>事件数据</summary><pre className="mt-2 whitespace-pre-wrap">{JSON.stringify(selected.payload, null, 2)}</pre></details>
    {rows.length > 0 && <details open={rows.length <= 4} className="mb-4"><summary className="text-xs mb-2">步骤事件 · {rows.length} 条</summary>
      {rows.map(row => <EventRow key={row.id} event={row} selected={selected.id === row.id} raw={false} select={() => select(row)} />)}
    </details>}
    {step > 0 && (snapshot ? <section aria-label="模型上下文">
      <header><Database size={16} /><b>模型上下文</b><small className="ml-auto">{snapshot.messages.length} 条 · {snapshot.char_count.toLocaleString()} 字符</small></header>
      {snapshot.messages.map((m, i) => <details key={i} open={snapshot.char_count < 1200} className="mb-2">
        <summary className="font-mono text-xs">{m.role}</summary>
        <pre className="my-2 whitespace-pre-wrap">{typeof m.content === 'string' && m.content || JSON.stringify(m, null, 2)}</pre>
      </details>)}
    </section> : <small>{snapshot === undefined ? '正在加载模型上下文…' : '未记录此步骤的模型上下文，或暂时无法读取。'}</small>)}
  </aside>
}

function containsId(row: TimelineEvent, id: string | null) {
  return id != null && (String(row.id) === id || (row.event_type === 'token_summary'
    && Number(row.payload.first_id) <= Number(id) && row.id >= Number(id)))
}

export default function TimelinePage() {
  const { sessionId, subagentId } = useParams<{ sessionId: string; subagentId: string }>()
  const agentId = subagentId || 'main'
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const runFilter = searchParams.get('run')
  const targetId = runFilter ? searchParams.get('event') : null
  const targetRef = useRef<HTMLButtonElement>(null)
  const [mode, setMode] = useState<TimelineMode>(targetId ? 'details' : 'overview')
  const raw = mode === 'raw'
  const [events, setEvents] = useState<TimelineEvent[]>([])
  const [selected, setSelected] = useState<TimelineEvent | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => { setMode(targetId ? 'details' : 'overview') }, [sessionId, agentId, targetId, runFilter])
  useEffect(() => {
    setEvents([]); setSelected(null); setError(false); setLoading(true)
    if (!sessionId) return
    const sid = sessionId
    let cancelled = false
    let cursor = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    async function load() {
      let delay = 1500
      try {
        const { events: rows, last_id, count, has_more } = await (raw
          ? api.getSessionEvents(sid, cursor, agentId, 'raw', runFilter ?? undefined)
          : runFilter ? api.getSessionEvents(sid, cursor, agentId, 'timeline', runFilter)
          : api.getSessionEvents(sid, cursor, agentId))
        if (cancelled) return
        const scoped = runFilter ? rows.filter(event => event.run_id === runFilter) : rows
        if (scoped.length) setEvents(prev => [...prev, ...scoped])
        const target = scoped.find(e => containsId(e, targetId))
        if (target) setSelected(target)
        if ((has_more ?? count === 2000) && last_id > cursor) delay = 0
        cursor = Math.max(cursor, last_id)
        setError(false)
      } catch {
        if (cancelled) return
        setError(true)
      }
      if (!cancelled) {
        setLoading(false)
        timer = setTimeout(load, delay)
      }
    }
    void load()
    return () => { cancelled = true; clearTimeout(timer) }
  }, [sessionId, agentId, runFilter, targetId, reload, raw])

  useEffect(() => {
    if (selected && containsId(selected, targetId)) targetRef.current?.scrollIntoView?.({ block: 'center' })
  }, [selected, targetId])

  const name = events.find(e => e.event_type === 'run_started' && typeof e.payload.name === 'string')?.payload.name
  const title = subagentId ? `${typeof name === 'string' ? name : subagentId} 的执行时间线` : '执行时间线'
  const visible = useMemo(() => raw ? events : compactStreams(events.filter(e =>
    (!runFilter || e.run_id === runFilter) && (e.event_type !== 'turn_journal' || !hiddenJournal.has(String(e.payload.event)))
  )), [events, raw, runFilter])
  const runs = new Map<string, TimelineEvent[]>()
  for (const e of visible) {
    if (!runs.has(e.run_id)) runs.set(e.run_id, [])
    runs.get(e.run_id)!.push(e)
  }
  const select = (e: TimelineEvent) => setSelected(selected?.id === e.id ? null : e)
  const stepRows = selected && mode === 'overview' ? visible.filter(e => e.run_id === selected.run_id && e.step_id === selected.step_id) : []
  return <div className="tl-page" onKeyDown={e => { if (e.key === 'Escape') setSelected(null) }}>
    <header className="tl-header">
      <button aria-label={subagentId ? '返回子代理' : '返回聊天'} onClick={() => navigate(sessionId
        ? subagentId ? `/chat/${sessionId}/subagent/${subagentId}` : `/chat/${sessionId}` : '/')}><ArrowLeft size={16} /></button>
      <h1>{title}</h1>
      <nav aria-label="展示方式" className="tl-modes">
        {(Object.keys(modes) as TimelineMode[]).map(id => <button key={id} aria-pressed={mode === id} onClick={() => { setSelected(null); setMode(id) }}>{modes[id]}</button>)}
      </nav>
      {runFilter && <button className="text-xs" onClick={() => {
        const next = new URLSearchParams(searchParams)
        next.delete('run'); next.delete('event'); setSearchParams(next)
      }}>查看全部运行</button>}
      <button onClick={() => setReload(value => value + 1)} title="重新加载" aria-label="重新加载"><RefreshCw size={16} /></button>
    </header>
    {error && <p role="alert" className="tl-warn px-6 py-2">加载执行记录失败，请重新加载。</p>}
    <div className="tl-content">
      <div className="tl-scroll">
        {sessionId && loading ? <p role="status" className="text-center py-12">正在加载执行记录…</p>
          : !sessionId || !visible.length ? !error && <div className="text-center py-12">
            <GitBranch className="mx-auto mb-2" size={24} />
            {!sessionId ? '请选择会话' : runFilter ? '这次运行没有可用的执行记录。' : subagentId ? '子代理暂时没有执行记录。' : '发送一条消息后，可在这里查看执行过程。'}
          </div> : [...runs.entries()].reverse().map(([runId, rows]) => mode === 'overview'
            ? <TimelineOverview key={runId} session={sessionId} events={rows} selected={selected} select={select} />
            : <section key={runId} className="tl-stream">
              <header><GitBranch size={16} /><code>{runId.slice(-8)}</code><small>{rows.length} 条事件</small></header>
              {rows.map((e, i) => <div key={e.id}>
                {e.step_id > 0 && e.step_id !== rows[i - 1]?.step_id && <div className="tl-step-title">步骤 {e.step_id}</div>}
                <EventRow event={e} raw={raw} targetRef={containsId(e, targetId) ? targetRef : undefined} selected={selected?.id === e.id} select={() => select(e)} />
              </div>)}
            </section>)}
      </div>
      {selected && sessionId && <Inspector key={`${sessionId}:${agentId}:${selected.run_id}:${selected.step_id}`}
        session={sessionId} agent={agentId} selected={selected} rows={stepRows} select={setSelected} />}
    </div>
  </div>
}
