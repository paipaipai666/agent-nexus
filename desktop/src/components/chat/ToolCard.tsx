import { useState } from 'react'
import { Check, ChevronRight, CircleAlert, Clock3, Puzzle, Wrench } from 'lucide-react'
import type { Message } from '../session/SessionManager'
import { toolIcon } from '../../utils/toolIcons'
import {
  formatDuration, toolAction, toolSubject, toolBodyKind, parseDiffLines, parseSearchHits,
  shellCommandFromArgs, toolBodyText, toolPathArg,
} from '../../utils/toolDisplay'
import '../../styles/toolActivity.css'

interface Props {
  msg: Message
  isMcp?: boolean
  onInspect?: () => void
}

export default function ToolCard({ msg, isMcp, onInspect }: Props) {
  const [expanded, setExpanded] = useState(false)
  const status = msg.toolStatus ?? 'done'
  const Icon = toolIcon(msg.toolName) || (isMcp ? Puzzle : Wrench)
  const subject = toolSubject(msg)
  const duration = formatDuration(msg.toolDurationMs)
  const path = toolPathArg(msg.toolArgs)
  return <div className="tool-activity tool-item">
    <button type="button" className="tool-line" aria-expanded={expanded} title={msg.toolName} onClick={() => {
      if (!expanded) onInspect?.()
      setExpanded(!expanded)
    }}>
      <Icon size={16} />
      <span className="tool-action">{toolAction(msg.toolName)}</span>
      <span className={`tool-subject${path && subject === path ? ' tool-path' : ''}`} title={subject}><bdi>{subject}</bdi></span>
      {duration && status !== 'running' && <time>{duration}</time>}
      {status === 'running' ? <span className="tool-busy"><Clock3 size={14} />执行中</span>
        : status === 'error' ? <span className="tool-error"><CircleAlert size={14} />失败</span>
        : <><Check size={14} /><span className="sr-only">已完成</span></>}
      <ChevronRight className="tool-chevron" size={14} />
    </button>
    {expanded && <div className="tool-insight">
      <div className="tool-caption"><code>{msg.toolName || 'tool'}</code>{isMcp && <span>MCP</span>}</div>
      {msg.toolArgs && Object.keys(msg.toolArgs).length > 0 && <details>
        <summary>调用参数</summary>
        <pre>{JSON.stringify(msg.toolArgs, null, 2)}</pre>
      </details>}
      <ToolBody msg={msg} />
    </div>}
  </div>
}

function ToolBody({ msg }: { msg: Message }) {
  const kind = toolBodyKind(msg.toolName)
  const body = toolBodyText(msg)
  const lines = kind === 'diff' || kind === 'plain' ? parseDiffLines(body) : null
  const hits = kind === 'search' ? parseSearchHits(body) : null
  const command = kind === 'shell' && shellCommandFromArgs(msg.toolArgs)
  if (lines) return <pre>{lines.map((line, i) => <span key={i} className={`tool-diff-${line.kind}`}>{line.text || ' '}{'\n'}</span>)}</pre>
  if (hits) return <div className="tool-hits">
    {hits.map((hit, i) => <div key={i}>
      <strong>{hit.title}</strong>
      {hit.url && <code>{hit.url}</code>}
      {hit.snippet && <p>{hit.snippet}</p>}
    </div>)}
    <details><summary>原始输出</summary><pre>{body}</pre></details>
  </div>
  return <>
    {command && <pre className="tool-command">$ {command}</pre>}
    {kind === 'file' && body && <div className="tool-caption">{toolPathArg(msg.toolArgs)} · {body.split('\n').length} 行</div>}
    <pre className={msg.toolStatus === 'error' ? 'tool-error' : undefined}>{body || (msg.toolStatus === 'running' ? '等待工具返回…' : '没有输出')}</pre>
  </>
}
