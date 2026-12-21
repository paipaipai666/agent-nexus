import type { TimelineEvent } from './api'

export type TimelineMode = 'overview' | 'details' | 'raw'

const streamTypes = new Set(['token', 'reasoning', 'stream_token', 'stream_reasoning', 'message_delta', 'token_summary'])
export const isStream = (e: TimelineEvent) => streamTypes.has(e.event_type)
export const isModel = (e: TimelineEvent) => e.event_type === 'turn_journal' && e.payload.event === 'LLM_CALL'
export const toolName = (e: TimelineEvent) => String(e.payload.name || e.payload.tool_name || '')
export function toolFailed(e: TimelineEvent) {
  if (e.event_type !== 'tool_done') return false
  const result = e.payload.result
  if (e.payload.error || (typeof result === 'object' && result && 'status' in result && result.status === 'error')) return true
  if (typeof result !== 'string') return false
  if (['web_fetch', 'web_search'].includes(toolName(e))) return /^Web (search|fetch) (unavailable|failed):|^No (web results found|content fetched)/.test(result)
  return toolName(e) === 'shell_exec' && /^(错误:|\[blocked\])|\nexit_code: -?[1-9]\d*\s*$/.test(result)
}

export function compactStreams(rows: TimelineEvent[]) {
  const result: TimelineEvent[] = []
  for (const row of rows) {
    if (!isStream(row)) { result.push(row); continue }
    const prev = result.at(-1)
    const merge = prev && isStream(prev) && prev.run_id === row.run_id && prev.step_id === row.step_id
    const base = merge ? prev.payload : {}
    const chars = [...String(row.payload.content ?? row.payload.text ?? '')].length
    const reasoning = row.event_type.includes('reasoning')
    const payload = {
      first_id: base.first_id ?? row.payload.first_id ?? row.id,
      chunks: Number(base.chunks ?? 0) + Number(row.payload.chunks ?? 1),
      content_chars: Number(base.content_chars ?? 0) + Number(row.payload.content_chars ?? (reasoning ? 0 : chars)),
      reasoning_chars: Number(base.reasoning_chars ?? 0) + Number(row.payload.reasoning_chars ?? (reasoning ? chars : 0)),
    }
    if (merge) result.pop()
    result.push({ ...row, event_type: 'token_summary', payload })
  }
  return result
}

export function stepGroups(events: TimelineEvent[]) {
  const steps = new Map<number, TimelineEvent[]>()
  for (const e of events) {
    if (e.step_id <= 0 && ['run_started', 'run_finished', 'run_persisted'].includes(e.event_type)) continue
    const key = e.step_id > 0 ? e.step_id : -e.id
    if (!steps.has(key)) steps.set(key, [])
    steps.get(key)!.push(e)
  }
  return [...steps.values()].map(rows => {
    const metrics = rows.filter(isModel)
    const model = metrics[0]
    const tools = rows.filter(e => e.event_type === 'tool_start')
    const results = rows.filter(e => e.event_type === 'tool_done')
    const failed = results.find(toolFailed)
    const issue = rows.find(e => e.event_type === 'error' || e.payload.event === 'ANSWER_VETOED' || e.payload.error === true)
    const skills = rows.filter(e => ['skill_auto_selected', 'skill_loaded'].includes(e.event_type))
    const stream = rows.filter(isStream).reduce((n, e) => n + Number(e.payload.chunks ?? 1), 0)
    const completed = new Set(results.map(e => e.payload.tool_call_id || e.payload.id).filter(Boolean))
    const pending = tools.filter(e => {
      const id = e.payload.tool_call_id || e.payload.id
      return id ? !completed.has(id) : !results.some(result => toolName(result) === toolName(e))
    })
    const calls = [...results, ...pending].sort((a, b) => a.id - b.id)
    const names = [...new Set(calls.map(toolName))]
    const label = names.length ? names.join(' · ') : issue ? '完成检查' : stream ? '生成回复' : model ? '模型调用' : String(rows[0].payload.skill || rows[0].event_type)
    const characters = rows.filter(isStream).reduce((n, e) => n + Number(e.payload.content_chars ?? 0) + Number(e.payload.reasoning_chars ?? 0), 0)
    const latency = metrics.reduce((n, e) => n + Number(e.payload.latency_ms ?? 0), 0)
    return { rows, model, calls, skills, stream, characters, label, failed, issue, latency,
      target: failed ?? issue ?? results[0] ?? tools[0] ?? model ?? rows[0] }
  })
}
