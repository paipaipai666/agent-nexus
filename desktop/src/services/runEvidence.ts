import type { TimelineEvent } from './api'

interface EvidenceEntry {
  eventId: number
  label: string
  exitCode?: string
}

export interface RunEvidence {
  writes: EvidenceEntry[]
  commands: EvidenceEntry[]
  failures: EvidenceEntry[]
}

export function runTimelinePath(sessionId: string, runId: string, eventId?: number) {
  const params = new URLSearchParams({ run: runId })
  if (eventId !== undefined) params.set('event', String(eventId))
  return `/chat/${encodeURIComponent(sessionId)}/timeline?${params}`
}

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : null
}

function label(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

export function collectRunEvidence(events: TimelineEvent[], runId: string): RunEvidence {
  const evidence: RunEvidence = { writes: [], commands: [], failures: [] }
  for (const event of events) {
    if (event.run_id !== runId || event.event_type !== 'tool_done') continue
    const payload = record(event.payload)
    if (!payload) continue
    const name = label(payload.tool_name) || label(payload.name)
    const args = record(payload.arguments)
    const result = record(payload.result)
    const write = name === 'file_write'
    const command = name === 'shell_exec'
    const description = (write ? label(result?.path) || label(args?.path) : command ? label(args?.command) : '') || name
    if (!description) continue
    const entry = { eventId: event.id, label: description }
    if (payload.error === true || (write && result?.status === 'error')) {
      evidence.failures.push(entry)
    } else if (write && result?.status === 'ok' && result.changed === true && label(result.path)) {
      evidence.writes.push(entry)
    } else if (command && label(args?.command)) {
      const output = typeof payload.result === 'string' ? payload.result.trimEnd() : ''
      const lines = output.split(/\r?\n/)
      const warningEnd = output.startsWith('[warning]') ? lines.indexOf('Only run commands you trust in this mode.') : -1
      const firstResultLine = lines[warningEnd + 1] ?? ''
      const hasOutput = /^(\[stdout\]|\[stderr\]|\[执行完成，无输出\])$/.test(firstResultLine)
      const exitCode = hasOutput ? /^exit_code: (-?\d+)$/.exec(lines.at(-1) ?? '')?.[1] : undefined
      const failed = exitCode !== undefined ? exitCode !== '0' : /^(错误:|\[blocked\])/.test(firstResultLine)
      const group = failed ? evidence.failures : evidence.commands
      group.push({ ...entry, exitCode })
    }
  }
  return evidence
}
