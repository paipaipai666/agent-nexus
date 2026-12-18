import type { Message, UpdateSession } from './sessionState'

interface Draft {
  answerId?: string
  reasoningId?: string
  frame?: number
  buffer: string
}

interface Chunk {
  content: string
  run_id?: string
  tok_seq?: number
  cursor?: number
}

type Cursor = { lastCursor: number }

export function createSessionStreams(update: UpdateSession, nextId: (sid: string) => number) {
  const drafts = new Map<string, Draft>()

  function draft(sid: string): Draft {
    let current = drafts.get(sid)
    if (!current) {
      current = { buffer: '' }
      drafts.set(sid, current)
    }
    return current
  }

  function drain(current: Draft) {
    if (current.frame !== undefined) cancelAnimationFrame(current.frame)
    current.frame = undefined
    const content = current.buffer
    current.buffer = ''
    return content
  }

  function flush(sid: string) {
    const current = drafts.get(sid)
    if (!current) return
    const content = drain(current)
    const id = current.answerId
    if (!id || !content) return
    update(sid, prev => {
      const step = prev.step
      if (step?.answer?.id !== id) return prev
      return { ...prev, step: { ...step, answer: { ...step.answer, content: step.answer.content + content } } }
    })
  }

  function reset(sid: string) {
    const current = drafts.get(sid)
    if (current) drain(current)
    drafts.delete(sid)
  }

  function replaceAnswer(sid: string, current: Draft, data: Chunk) {
    const id = current.answerId ?? `a-${nextId(sid)}`
    current.answerId = id
    const timestamp = new Date()
    update(sid, prev => {
      const existing = prev.step?.answer
      const answer: Message = existing?.id === id ? { ...existing, content: data.content } : {
        id, timestamp, role: 'assistant', runId: data.run_id || prev.currentRunId || undefined, content: data.content,
      }
      return { ...prev, step: { process: prev.step?.process ?? [], answer } }
    })
  }

  function token(sid: string, data: Chunk, cursor?: Cursor) {
    if (cursor) {
      if (data.tok_seq && data.tok_seq > 0 && data.tok_seq <= cursor.lastCursor) return
      cursor.lastCursor = data.tok_seq && data.tok_seq > 0 ? data.tok_seq : cursor.lastCursor + 1
    }
    const current = draft(sid)
    if (!current.answerId) return replaceAnswer(sid, current, data)
    current.buffer += data.content
    if (current.frame !== undefined) return
    current.frame = requestAnimationFrame(() => {
      current.frame = undefined
      if (drafts.get(sid) === current) flush(sid)
    })
  }

  function snapshot(sid: string, data: Chunk, cursor?: Cursor) {
    if (cursor && data.cursor != null) cursor.lastCursor = data.cursor
    if (!data.content) return
    const current = draft(sid)
    drain(current)
    replaceAnswer(sid, current, data)
  }

  function thought(sid: string, content: string, streaming: boolean) {
    if (!content) return
    const current = draft(sid)
    const previous = streaming && current.reasoningId
    const id = previous || `${streaming ? 'r' : 't'}-${nextId(sid)}`
    current.reasoningId = streaming ? id : undefined
    const timestamp = new Date()
    update(sid, prev => {
      const process = prev.step?.process ?? []
      const message: Message = { id, role: 'system', content, timestamp }
      const next = previous ? process.map(m => m.id === id ? { ...m, content: m.content + content } : m) : [...process, message]
      return { ...prev, step: { process: next, answer: prev.step?.answer ?? null } }
    })
  }

  return {
    token, snapshot, flush, reset, thought,
    finish(sid: string) { flush(sid); reset(sid) },
    dispose() { for (const sid of drafts.keys()) reset(sid) },
  }
}

export type SessionStreams = ReturnType<typeof createSessionStreams>
