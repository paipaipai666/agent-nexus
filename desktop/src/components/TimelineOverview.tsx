import { useState, type CSSProperties } from 'react'
import { ArrowUpRight, ChevronRight, CircleAlert, CircleCheck, Clock3, CornerDownRight, Cpu, Layers3, ListTree, MessageSquareText, Wrench } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { TimelineEvent } from '../services/api'
import { isModel, stepGroups, toolFailed, toolName } from '../services/timeline'
import { toolAction, toolSubject } from '../utils/toolDisplay'
import { toolIcon } from '../utils/toolIcons'
import '../styles/timeline.css'

const statuses: Record<string, string> = {
  finished: '已结束', partial: '部分完成', blocked: '任务受阻', failed: '执行失败', interrupted: '已中断', empty_answer: '未生成回复',
}
const seconds = (ms: number) => ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(2)} s`
const count = (value: number) => value.toLocaleString('zh-CN')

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

function CallBranch({ e, session, select, selected }: Omit<Props, 'events'> & { e: TimelineEvent }) {
  const child = childId(e)
  const duration = e.payload.duration_ms
  const skill = e.event_type.startsWith('skill_')
  const name = skill ? String(e.payload.skill) : toolName(e)
  const Icon = skill ? Layers3 : toolIcon(name) ?? Wrench
  return <div className="tl-branch">
    <button className={toolFailed(e) ? 'tl-warn' : ''} aria-pressed={selected?.id === e.id} onClick={() => select(e)}>
      <CornerDownRight size={14} /><Icon size={16} /><span>{name}</span>
      {toolFailed(e) && <small>失败</small>}
      {typeof duration === 'number' && <time>{seconds(duration)}</time>}
    </button>
    {child && <ChildLink session={session} id={child} />}
  </div>
}

export default function TimelineOverview({ events, session, selected, select }: Props) {
  const [expanded, setExpanded] = useState(false)
  const [measure, setMeasure] = useState<'latency' | 'characters'>('latency')
  const steps = stepGroups(events)
  const end = events.find(e => e.event_type === 'run_finished')?.payload
  const models = events.filter(isModel)
  const sum = (field: string) => models.reduce((n, e) => n + Number(e.payload[field] || 0), 0)
  const input = Number(end?.input_tokens ?? sum('input_tokens'))
  const output = Number(end?.output_tokens ?? sum('output_tokens'))
  const results = events.filter(e => e.event_type === 'tool_done')
  const failures = results.filter(toolFailed)
  const model = [...new Set(models.map(e => e.payload.model).filter(Boolean))].join(' / ')
  const chunks = steps.reduce((n, s) => n + s.stream, 0)
  const children = [...new Set(results.map(childId).filter(Boolean))]
  const latency = sum('latency_ms')
  const characters = steps.reduce((n, s) => n + s.characters, 0)
  const chars = characters > 0 && (measure === 'characters' || !latency)
  const total = chars ? characters : latency
  const unit = (n: number) => chars ? `${count(Math.round(n))} 字符` : seconds(n)
  const status = statuses[String(end?.status)]
  const first = events[0]
  const issue = failures[0] ?? steps.find(s => s.issue)?.issue
  const reason = String(end?.reason || issue?.payload.reason || (typeof issue?.payload.result === 'string' ? issue.payload.result : '') || '')
  const warning = !!status && end?.status !== 'finished'
  const Status = warning ? CircleAlert : status ? CircleCheck : Clock3
  const showCache = models.some(e => e.payload.cache_hit_tokens != null) && input > 0
  const size = (n: number) => total ? `${100 * n / total}%` : '0%'
  let offset = 0
  return <section className="tl-run" aria-label={`运行 ${first.run_id}`}>
    <header className="tl-head">
      <h2 className={warning ? 'tl-warn' : ''}><Status size={20} />{status || '运行记录'}</h2>
      {model && <span className="tl-model">{model}</span>}
      <time>{new Date(first.ts * 1000).toLocaleString('zh-CN', { hour12: false })}</time>
      <code title={first.run_id}>{first.run_id.slice(-8)}</code>
    </header>
    {(reason || failures.length > 0) && <div className="tl-reason">
      {reason && <span title={reason}>{reason.slice(0, 200)}</span>}
      {issue && <button onClick={() => select(issue)}>{failures.length ? `${failures.length} 次失败` : '查看异常'}<ChevronRight size={14} /></button>}
    </div>}
    {steps.length > 0 && <>
      <dl className="tl-metrics">
        <div><dt>模型耗时</dt><dd>{latency ? seconds(latency) : '—'}</dd></div>
        <div><dt>执行步骤</dt><dd>{steps.length}{models.length > 0 && <small>{models.length} 次模型调用</small>}</dd></div>
        <div><dt>工具成功</dt><dd>{results.length ? <>{results.length - failures.length}<span> / {results.length}</span></> : '—'}</dd></div>
        <div title={`输入 ${count(input)} · 输出 ${count(output)}`}><dt>Token 用量</dt><dd>{input || output ? count(input + output) : '—'}{showCache && <small>缓存命中 {Math.round(sum('cache_hit_tokens') * 100 / input)}%</small>}</dd></div>
      </dl>
      <div className="tl-plot">
        <div className="tl-actions">
          <h3>执行路径</h3>
          {latency > 0 && characters > 0 && <div className="tl-measures" role="group" aria-label="度量方式">
            <button aria-pressed={!chars} onClick={() => setMeasure('latency')}>模型耗时</button>
            <button aria-pressed={chars} onClick={() => setMeasure('characters')}>输出字符</button>
          </div>}
          {steps.some(s => s.calls.length || s.skills.length) && <button className="tl-toggle" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}><ListTree size={16} />调用关系</button>}
        </div>
        <div className="tl-axis">
          <span>{!total ? '按步骤顺序' : chars ? '累计输出（含推理）' : '累计模型耗时'}</span>
          {total > 0 && <div>{[0, .25, .5, .75, 1].map(t => <time key={t}>{t === 0 ? '0' : unit(total * t)}</time>)}</div>}
        </div>
        {steps.map(({ rows, model, latency, characters, issue, failed, target, label, calls, skills, stream }, i) => {
          const active = rows.some(e => e.id === selected?.id)
          const value = chars ? characters : latency
          const style = { '--start': size(offset), '--span': size(value) } as CSSProperties
          offset += value
          const index = target.step_id || i + 1
          const name = calls[0] && toolName(calls[0])
          const Icon = name ? toolIcon(name) ?? Wrench : stream ? MessageSquareText : Cpu
          const pending = calls.some(e => e.event_type === 'tool_start')
          const args = rows.find(e => e.event_type === 'tool_start')?.payload.arguments
          const subject = args && typeof args === 'object' ? toolSubject({ toolName: name, toolArgs: args as Record<string, unknown> }) : ''
          const action = name ? toolAction(name) : label
          const detail = subject || (!expanded && action !== label ? label : !expanded ? String(skills[0]?.payload.skill ?? '') : '')
          return <div key={rows[0].id} role="group" aria-label={`步骤 ${index} 的调用关系`}>
            <button type="button" data-testid="timeline-step" aria-pressed={active} style={style}
              className={`tl-step${failed || issue ? ' tl-problem' : ''}`} onClick={() => select(expanded ? model ?? target : target)}>
              <span className="tl-identity">
                <small>{String(index).padStart(2, '0')}</small><Icon size={16} />
                <span><b>{action}{calls.length > 1 && <small> × {calls.length}</small>}</b>
                  {detail && <small title={detail}>{detail}</small>}
                </span>
              </span>
              <span className="tl-track" aria-hidden="true">{value > 0 && <span className="tl-bar" />}</span>
              <span className="tl-value">
                <time>{value > 0 ? unit(value) : total ? '—' : new Date(target.ts * 1000).toLocaleTimeString('zh-CN')}</time>
                {(failed || issue || pending) && <small>{failed ? '工具失败' : issue ? '需要检查' : '未见结果'}</small>}
              </span>
              <ChevronRight size={16} />
            </button>
            {expanded && [...skills, ...calls].map(e => <CallBranch key={e.id} e={e} session={session} selected={selected} select={select} />)}
          </div>
        })}
        <footer>{chunks > 0 && <span>已合并 {count(chunks)} 个片段</span>}{input + output > 0 && <span>输入 {count(input)} · 输出 {count(output)} Token</span>}</footer>
      </div>
    </>}
    {!expanded && children.map(id => <ChildLink key={id} session={session} id={id} />)}
  </section>
}
