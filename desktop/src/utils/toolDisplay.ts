
const actions: Record<string, string> = {
  file_read: '读取', read_file: '读取', file_read_text: '读取', file_list: '浏览目录',
  file_write: '写入', write_file: '写入', file_edit: '编辑', edit_file: '编辑', apply_patch: '应用补丁',
  web_search: '搜索网页', web_fetch: '访问网页', grep_search: '搜索代码', history_search: '搜索历史',
  shell_exec: '运行', bash: '运行', run_command: '运行', python_execute: '运行 Python',
  skill_load: '加载技能', skill_list: '查看技能', subagent_run: '委派任务', subagent_start: '启动子代理',
  subagent_wait: '等待子代理', todo_add: '添加待办', todo_list: '查看待办', todo_update: '更新待办',
}

export function toolAction(name = '') {
  return Object.prototype.hasOwnProperty.call(actions, name) ? actions[name] : name || '工具调用'
}

export function toolSubject(msg: { toolName?: string; toolArgs?: Record<string, unknown> }) {
  const args = msg.toolArgs
  if (!args) return ''
  if (msg.toolName === 'grep_search' && typeof args.pattern === 'string') return args.pattern
  if (msg.toolName === 'web_fetch' && Array.isArray(args.urls)) return args.urls.join(' · ')
  if (msg.toolName === 'skill_load' && typeof args.id === 'string') return args.id
  return toolPathArg(args) || shellCommandFromArgs(args) || toolArgSummary(msg)
}

const ARG_SUMMARY_KEYS = [
  'file_path', 'filepath', 'path', 'file', 'filename',
  'query', 'q', 'pattern', 'search', 'regex',
  'command', 'cmd', 'code',
  'url', 'uri', 'link',
  'text', 'content', 'message', 'prompt', 'task', 'question',
]

export function toolArgSummary(msg: { toolArgs?: Record<string, unknown> }): string {
  const args = msg.toolArgs
  if (!args || typeof args !== 'object') return ''
  for (const key of ARG_SUMMARY_KEYS) {
    const v = args[key]
    if (typeof v === 'string' && v.trim()) return truncateOneLine(v.trim())
    if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  }
  for (const v of Object.values(args)) {
    if (typeof v === 'string' && v.trim()) return truncateOneLine(v.trim())
    if (typeof v === 'number') return String(v)
  }
  return ''
}

function truncateOneLine(s: string, max = 64): string {
  const one = s.replace(/\s+/g, ' ')
  return one.length > max ? one.slice(0, max - 1) + '…' : one
}

export function formatDuration(ms?: number): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return ''
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)}s`
  const m = Math.floor(ms / 60_000)
  const s = Math.round((ms % 60_000) / 1000)
  return s ? `${m}m${s}s` : `${m}m`
}

export type ToolBodyKind = 'diff' | 'search' | 'shell' | 'file' | 'plain'

const DIFF_TOOLS = new Set(['file_write', 'file_edit', 'edit_file', 'write_file', 'apply_patch'])
const SEARCH_TOOLS = new Set(['web_search', 'web_fetch', 'grep_search', 'history_search'])
const SHELL_TOOLS = new Set(['shell_exec', 'python_execute', 'bash', 'execute_command', 'run_command'])
const FILE_TOOLS = new Set(['file_read', 'read_file', 'file_list', 'file_read_text'])

export function toolBodyKind(toolName?: string): ToolBodyKind {
  const n = (toolName || '').toLowerCase()
  if (DIFF_TOOLS.has(n)) return 'diff'
  if (SHELL_TOOLS.has(n)) return 'shell'
  if (SEARCH_TOOLS.has(n)) return 'search'
  if (FILE_TOOLS.has(n)) return 'file'
  return 'plain'
}

export interface DiffLine { kind: 'hunk' | 'add' | 'del' | 'ctx'; text: string }

export function parseDiffLines(text: string): DiffLine[] | null {
  const lines = text.split('\n')
  let score = 0
  for (const l of lines) {
    if (l.startsWith('@@')) score += 2
    else if (l.startsWith('+') && !l.startsWith('+++')) score += 1
    else if (l.startsWith('-') && !l.startsWith('---')) score += 1
  }
  if (score < 2) return null
  return lines.map(l => {
    if (l.startsWith('@@')) return { kind: 'hunk' as const, text: l }
    if (l.startsWith('+') && !l.startsWith('+++')) return { kind: 'add' as const, text: l }
    if (l.startsWith('-') && !l.startsWith('---')) return { kind: 'del' as const, text: l }
    return { kind: 'ctx' as const, text: l }
  })
}

export interface SearchHit { title: string; url: string; snippet: string }

export function parseSearchHits(text: string): SearchHit[] | null {
  const hits: SearchHit[] = []
  const lines = text.split('\n')
  let cur: SearchHit | null = null
  for (const line of lines) {
    const titleMatch = line.match(/^\[(\d+)\]\s*(.+)$/)
    const urlMatch = line.match(/^URL:\s*(\S+)/)
    if (titleMatch) {
      if (cur) hits.push(cur)
      cur = { title: titleMatch[2].trim(), url: '', snippet: '' }
      continue
    }
    if (urlMatch && cur) {
      cur.url = urlMatch[1]
      continue
    }
    if (cur && line.trim() && !cur.snippet) {
      cur.snippet = line.trim()
    }
  }
  if (cur) hits.push(cur)
  return hits.length ? hits : null
}

export function shellCommandFromArgs(args?: Record<string, unknown>): string {
  if (!args) return ''
  for (const k of ['command', 'cmd', 'code', 'script']) {
    const v = args[k]
    if (typeof v === 'string' && v.trim()) return v.trim()
  }
  return ''
}

export function toolResultText(result: unknown): string {
  if (typeof result === 'string') return result
  if (result && typeof result === 'object') {
    if ('patch' in result && typeof result.patch === 'string' && result.patch) return result.patch
    if ('preview' in result && result.preview && typeof result.preview === 'object'
      && 'text' in result.preview && typeof result.preview.text === 'string' && result.preview.text) return result.preview.text
    if ('message' in result && typeof result.message === 'string') return result.message
  }
  return result == null ? '' : JSON.stringify(result, null, 2)
}

export function toolBodyText(msg: { toolResult?: string; content?: string }): string {
  return (msg.toolResult ?? msg.content ?? '').trim()
}

export function toolPathArg(args?: Record<string, unknown>): string {
  if (!args) return ''
  for (const k of ARG_SUMMARY_KEYS) {
    const v = args[k]
    if (typeof v === 'string' && v.trim() && (k.includes('path') || k.includes('file') || k === 'filename')) {
      return v.trim()
    }
  }
  return ''
}
