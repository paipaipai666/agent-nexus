import { useState, type CSSProperties } from 'react'
import { Activity, ArrowUpRight, Clock, Cpu, Layers3, Wrench } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { TimelineEvent } from '../services/api'
import { isModel, stepGroups, toolFailed, toolName } from '../services/timeline'
import '../styles/timeline.css'

const statuses: Record<string, string> = {
  finished: '已结束', partial: '部分完成', blocked: '任务受阻', failed: '执行失败', interrupted: '已中断', empty_answer: '未生成回复',
}
const seconds = (ms: number) => ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(2)} s`
const count = (value: number) => value.toLocaleString()

function childId(event: TimelineEvent) {
  if (!['subagent_run', 'subagent_start'].includes(toolName(event))) return ''
  try {
    const result = typeof event.payload.result === 'string' ? JSON.parse(event.payload.result) : event.payload.result
    return typeof result?.subagent_id === 'string' ? result.subagent_id : ''
  } catch { return '' }
}

interface Props {
  events: TimelineEvent[]
  session: string
  selected: TimelineEvent | null
  select: (e: TimelineEvent) => void
}

function ChildLink({ session, id }: { session: string; id: string }) {
  return <Link className="tl-child" to={`/chat/${encodeURIComponent(session)}/subagent/${encodeURIComponent(id)}/timeline`}>子代理 {id.slice(-8)} <ArrowUpRight size={14} /></Link>
}

export default function TimelineOverview({ events, session, selected, select }: Props) {
  const [expanded, setExpanded] = useState(false)
  const steps = stepGroups(events)
  const end = events.find(e => e.event_type === 'run_finished')?.payload
  const models = events.filter(isModel)
  const sum = (field: string) => models.reduce((n, e) => n + Number(e.payload[field] || 0), 0)
  const input = Number(end?.input_tokens ?? sum('input_tokens'))
  const output = Number(end?.output_tokens ?? sum('output_tokens'))
  const results = events.filter(e => e.event_type === 'tool_done')
  const failures = results.filter(toolFailed).length
  const model = [...new Set(models.map(e => e.payload.model).filter(Boolean))].join(' / ')
  const peak = Math.max(1, ...steps.map(s => s.latency))
  const chunks = steps.reduce((n, s) => n + s.stream, 0)
  const children = [...new Set(results.map(childId).filter(Boolean))]
  const total = sum('latency_ms')
  const status = statuses[String(end?.status)]
  const first = events[0]
  return <section className="tl-run" aria-label={`运行 ${first.run_id}`}>
    <header className="tl-head">
      <span className="tl-identity"><Activity size={16} />{model || '运行记录'} <small>{first.run_id.slice(-8)}</small></span>
      <span className="tl-identity"><small>{new Date(first.ts * 1000).toLocaleString()}</small>
        {status && <span className={end?.status === 'finished' ? '' : 'tl-warn'}>{status}</span>}
      </span>
    </header>
    {steps.length > 0 && <>
      <div className="tl-metrics">
        <div><small><Layers3 />执行步骤</small><strong>{steps.length}</strong><small>已合并 {count(chunks)} 个片段</small></div>
        <div><small><Clock />模型耗时</small><strong>{total ? seconds(total) : '—'}</strong><small>{models.length ? `${models.length} 次调用` : '缺少调用记录'}</small></div>
        <div><small><Wrench />工具成功</small><strong>{results.length ? `${results.length - failures} / ${results.length}` : '—'}</strong><small className={failures ? 'tl-warn' : ''}>{failures ? `${failures} 次失败` : results.length ? '已返回结果' : '暂无结果'}</small></div>
        <div><small><Cpu />Token 用量</small><strong>{input || output ? count(input + output) : '—'}</strong><small>{models.length && input ? `缓存命中 ${Math.round(sum('cache_hit_tokens') * 100 / input)}%` : '无缓存统计'}</small></div>
      </div>
      <div className="tl-plot">
        <div className="tl-head"><b>执行路径</b>
          <small>{total ? '柱高表示模型耗时' : '按调用顺序排列'} · 选择步骤查看详情</small>
          {steps.some(step => step.calls.length || step.skills.length) && <button className="tl-toggle" aria-pressed={expanded} onClick={() => setExpanded(value => !value)}>调用关系</button>}
        </div>
        <div className="tl-flow" role="group" aria-label="步骤与工具">
          {steps.map(({ rows, model, latency, issue, failed, target, label, calls, skills }, i) => {
            const active = rows.some(e => e.id === selected?.id)
            const hint = calls[0]?.event_type === 'tool_start' && !rows.some(e => e.event_type === 'tool_done') ? `${toolName(calls[0])} ${JSON.stringify(calls[0].payload.arguments || {})}` : label
            const height = 10 + Math.round(52 * latency / peak)
            const index = target.step_id || i + 1
            return <div key={rows[0].id} className="tl-lane" role="group" aria-label={`步骤 ${index} 的调用关系`}>
              <button type="button" data-testid="timeline-step" aria-pressed={active}
              className={`tl-step ${failed || issue ? 'tl-problem' : ''}`} onClick={() => select(expanded ? model ?? target : target)} title={hint}>
              <small>{model && <span className="sr-only">LLM call </span>}{String(target.step_id || i + 1).padStart(2, '0')}　{latency ? seconds(latency) : new Date(target.ts * 1000).toLocaleTimeString()}</small>
              <span aria-hidden="true" className="tl-track">
                <span className="tl-block" style={{ '--height': `${height}px` } as CSSProperties}><i /><i /><i /></span>
              </span>
              <b>{expanded ? `步骤 ${index}` : hint}</b>
              <small className={failed || issue ? 'tl-warn' : ''}>{failed ? '工具失败' : issue ? '需要检查' : calls.length ? `${calls.length} 次工具调用` : '模型输出'}</small>
              {!expanded && skills.map(e => <small key={e.id} className="tl-skill">↳ {String(e.payload.skill)}</small>)}
              </button>
              {expanded && [...skills, ...calls].map(e => {
                const child = childId(e)
                const duration = e.payload.duration_ms
                const skill = e.event_type.startsWith('skill_')
                const name = skill ? String(e.payload.skill) : toolName(e)
                return <div className="tl-branch" key={e.id}>
                  <button className={toolFailed(e) ? 'tl-warn' : ''} aria-pressed={selected?.id === e.id} title={name} onClick={() => select(e)}>
                    {skill ? <Layers3 size={14} /> : <Wrench size={14} />}<span>{name}</span>
                    {typeof duration === 'number' && <small>{seconds(duration)}</small>}
                  </button>
                  {child && <ChildLink session={session} id={child} />}
                </div>
              })}
            </div>
          })}
        </div>
      </div>
    </>}
    {!expanded && children.map(id => <ChildLink key={id} session={session} id={id} />)}
    {!!end?.reason && <p className="tl-warn">{String(end.reason)}</p>}
    {failures > 0 && !end?.reason && <p className="tl-warn">{String(results.find(toolFailed)?.payload.result || '工具执行未成功').slice(0, 160)}</p>}
  </section>
}
