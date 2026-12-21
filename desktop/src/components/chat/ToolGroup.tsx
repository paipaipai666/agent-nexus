import { useState } from 'react'
import { ChevronRight, Layers3 } from 'lucide-react'
import type { Message } from '../session/SessionManager'
import { formatDuration, toolAction } from '../../utils/toolDisplay'
import ToolCard from './ToolCard'

function summary(messages: Message[]) {
  const counts = new Map<string, number>()
  for (const m of messages) {
    const action = toolAction(m.toolName)
    counts.set(action, (counts.get(action) ?? 0) + 1)
  }
  return [...counts].map(([action, n]) => ['读取', '写入', '编辑'].includes(action)
    ? `${action} ${n} 个文件` : `${action} ${n} 次`).join(' · ')
}

export default function ToolGroup({ msgs, mcpNames }: { msgs: Message[]; mcpNames: Record<string, true> }) {
  const [open, setOpen] = useState<boolean>()
  const failed = msgs.filter(m => m.toolStatus === 'error').length
  const running = msgs.filter(m => m.toolStatus === 'running').length
  const expanded = msgs.length === 1 || (open ?? (failed + running > 0))
  const duration = msgs.every(m => m.toolDurationMs != null) && !running
    ? formatDuration(msgs.reduce((total, m) => total + (m.toolDurationMs ?? 0), 0)) : ''
  const label = summary(msgs)
  return <div className="max-w-3xl mx-auto px-6 py-2">
    <div className="tool-activity">
      {msgs.length > 1 && <button type="button" className="tool-line tool-batch" aria-expanded={expanded} onClick={() => setOpen(!expanded)}>
        <Layers3 size={16} />
        <span className="tool-subject" title={label}>{label}</span>
        {running > 0 && <span className="tool-busy">{running} 项执行中</span>}
        {failed > 0 && <span className="tool-error">{failed} 次失败</span>}
        {duration && <time title="各次调用耗时之和">{duration}</time>}
        <ChevronRight className="tool-chevron" size={14} />
      </button>}
      {expanded && <div className={msgs.length > 1 ? 'tool-steps' : undefined}>
        {msgs.map(m => <ToolCard key={m.id} msg={m} isMcp={mcpNames[m.toolName ?? ''] === true} onInspect={() => setOpen(true)} />)}
      </div>}
    </div>
  </div>
}
