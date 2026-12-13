import type { Message } from '../components/session/SessionManager'

const REACTION_EMOJI: Record<string, string> = {
  like: '👍',
  dislike: '👎',
  love: '🤩',
  sad: '😔',
  thinking: '🤔',
  speechless: '😑',
  surprised: '😲',
  sleepy: '🥱',
}

const REACTION_TOOL = 'express_reaction'

const cleanToolContent = (content: string): {
  name: string
  display: string
  args: Record<string, unknown>
} => {
  const actionMatch = content.match(/^Action:\s*(\w+)\[/)
  const name = actionMatch ? actionMatch[1] : 'tool'
  let args: Record<string, unknown> = {}
  if (actionMatch) {
    const argsStart = actionMatch.index! + actionMatch[0].length - 1
    const obsIdx = content.indexOf('\nObservation:')
    const searchEnd = obsIdx >= 0 ? obsIdx : content.length
    const argsEnd = content.lastIndexOf(']', searchEnd)
    if (argsEnd > argsStart) {
      try {
        const parsed = JSON.parse(content.slice(argsStart + 1, argsEnd))
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) args = parsed as Record<string, unknown>
      } catch {  }
    }
  }
  const obsIdx = content.indexOf('\nObservation:')
  let display = obsIdx >= 0 ? content.slice(obsIdx + 13).trim() : content
  if (display.length > 500) display = display.slice(0, 500) + '\n...(truncated)'
  return { name, display, args }
}

function parseReactionTool(content: string): { emoji: string; comment: string } | null {
  const argsMatch = content.match(/^Action:\s*express_reaction\[(\{.*\})\]/)
  if (!argsMatch) return null
  try {
    const args = JSON.parse(argsMatch[1]) as { reaction?: string; comment?: string }
    if (!args.reaction) return null
    return { emoji: REACTION_EMOJI[args.reaction] || '', comment: args.comment || '' }
  } catch {
    return null
  }
}

type HistoryRow = { id?: string; role: string; content: string; ts?: number }

export interface HistoryPage {
  messages: Message[]
  leadingReaction?: Message['reaction']
}

export function transformHistoryMessages(stm: HistoryRow[]): Message[] {
  return transformHistoryPage(stm).messages
}

export function transformHistoryPage(stm: HistoryRow[]): HistoryPage {
  const transformed: Message[] = []
  let leadingReaction: Message['reaction']
  let lastUser = -1
  let idx = 0
  let pendingTools: Message[] = []

  const flushPendingTools = () => {
    for (const t of pendingTools) { t.id ||= `h-${idx++}`; transformed.push(t) }
    pendingTools = []
  }

  for (const m of stm) {
    const messageId = () => m.id ? `h-db-${m.id}` : `h-${idx++}`
    const role = m.role
    const content = (m.content || '').trim()
    const ts = new Date(m.ts == null ? Date.now() : m.ts < 1e11 ? m.ts * 1000 : m.ts)

    if (!content) continue
    if (role === 'system' && content.startsWith('[上下文已裁剪]')) continue
    if (role === 'system' && content.startsWith('[恢复文件]')) continue

    if (role === 'system' && content.startsWith('[思考过程]')) {
      const reasoning = content.replace(/^\[思考过程\]\s*/, '').trim()
      if (reasoning) {
        flushPendingTools()
        transformed.push({ id: messageId(), role: 'system', content: reasoning, timestamp: ts })
      }
      continue
    }

    if (role === 'system' && content.startsWith('[最终答案]')) {
      const answer = content.replace(/^\[最终答案\]\s*/, '').trim()
      if (answer) { flushPendingTools(); transformed.push({ id: messageId(), role: 'assistant', content: answer, timestamp: ts }) }
      continue
    }

    if (role === 'system' && content.startsWith('[会话摘要]')) {
      const summary = content.replace(/^\[会话摘要\]\s*/, '').trim()
      if (summary) {
        flushPendingTools()
        const display = summary.length > 300 ? summary.slice(0, 300) + '…' : summary
        transformed.push({ id: messageId(), role: 'system', content: `[Context compacted] ${display}`, timestamp: ts })
      }
      continue
    }

    if (role === 'user') {
      flushPendingTools()
      lastUser = transformed.length
      transformed.push({ id: messageId(), role: 'user', content, timestamp: ts, timestampEstimated: m.ts == null })
      continue
    }

    if (role === 'tool') {
      if (content.startsWith(`Action: ${REACTION_TOOL}[`)) {
        const reaction = parseReactionTool(content)
        if (reaction) {
          if (lastUser < 0) leadingReaction = reaction
          else transformed[lastUser] = { ...transformed[lastUser], reaction }
        }
        continue
      }
      const { name, display, args } = cleanToolContent(content)
      pendingTools.push({
        id: messageId(),
        role: 'tool',
        content: display,
        toolResult: display,
        toolName: name,
        toolArgs: args,
        toolStatus: 'done',
        timestamp: ts,
      })
      continue
    }

    if (role === 'assistant') { flushPendingTools(); transformed.push({ id: messageId(), role: m.id ? 'assistant' : 'system', content, timestamp: ts }); continue }

    if (role === 'system') { flushPendingTools(); transformed.push({ id: messageId(), role: 'system', content, timestamp: ts }) }
  }

  flushPendingTools()
  return { messages: transformed, leadingReaction }
}

function trimPersistedTurns(rows: Message[], live: Message[]) {
  let end = rows.length
  let response: string | undefined
  for (let index = live.length - 1; index >= 0 && end > 0; index--) {
    const local = live[index]
    if (local.role === 'assistant') response = local.content.trim()
    if (local.role !== 'user') continue
    const reply = response
    response = undefined
    if (!local.clientMessageId) break
    const answer = rows[end - 1].role === 'assistant' ? rows[end - 1] : undefined
    const questionIndex = answer ? end - 2 : end - 1
    const stored = rows[questionIndex]
    if (stored?.role !== 'user' || !stored.id.startsWith('h-db-') || stored.timestampEstimated) break
    if (stored.timestamp < local.timestamp || stored.content !== local.content.trim()) continue
    if (reply !== undefined && answer?.content !== reply) continue
    end = questionIndex
  }
  return rows.slice(0, end)
}

export function prependHistoryPage(page: HistoryPage, current: HistoryPage, first: boolean): HistoryPage {
  const known = new Set(current.messages.map(m => m.id))
  const rows = page.messages.filter(m => {
    if (known.has(m.id)) return false
    known.add(m.id)
    return true
  })
  let leadingReaction = page.leadingReaction
  if (current.leadingReaction) {
    const user = rows.map(m => m.role).lastIndexOf('user')
    if (user === -1) leadingReaction = current.leadingReaction
    else rows[user] = { ...rows[user], reaction: current.leadingReaction }
  }
  const incoming = first ? trimPersistedTurns(rows, current.messages) : rows
  return { messages: [...incoming, ...current.messages], leadingReaction }
}
