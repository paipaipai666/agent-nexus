import { useId, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronDown, ChevronRight, ShieldAlert } from 'lucide-react'
import { useSession, type Message } from '../session/SessionProvider'
import { isUnresolvedApproval, PLAN_REVIEW_MARKER } from '../../services/approvals'
import { useCollaborationStore } from '../../services/collaborationStore'
import { replyableQuestions, type Communication } from '../../services/subagentWorkspace'

function taskTitle(messages: Message[], sessionId: string) {
  for (let index = messages.length - 1; index >= 0; index--) {
    const message = messages[index]
    if (message.role !== 'user') continue
    const title = message.content.trim() || message.attachments?.map(file => file.name).join('、')
    if (title) return title
  }
  return `会话 ${sessionId.slice(0, 8)}`
}

function availableQuestions(workspaces: ReturnType<typeof useCollaborationStore.getState>['sessions']) {
  const questions: { message: Communication; agentName: string }[] = []
  for (const [sessionId, workspace] of Object.entries(workspaces)) {
    for (const [agentId, messages] of workspace.messages) {
      const agent = workspace.agents.get(agentId)
      if (!agent) continue
      for (const message of replyableQuestions(messages, sessionId, agent)) {
        questions.push({ message, agentName: agent.name })
      }
    }
  }
  return questions
}

function TaskLink({ to, status, title, cwd }: { to: string; status: string; title: string; cwd?: string | null }) {
  const project = cwd?.split(/[\\/]/).filter(Boolean).at(-1) ?? cwd
  return (
    <Link to={to} className="btn-ghost flex items-center gap-3 text-sm max-w-full">
      <span className="shrink-0" style={{ color: 'var(--amber)' }}>{status}</span>
      <span className="truncate" title={title}>{title}</span>
      {project && <span className="truncate" title={cwd ?? undefined} style={{ color: 'var(--fg-secondary)' }}>{project}</span>}
    </Link>
  )
}

export default function PendingWork() {
  const { sessions } = useSession()
  const workspaces = useCollaborationStore(state => state.sessions)
  const [expanded, setExpanded] = useState(false)
  const listId = useId()
  const approvals = [...sessions.values()].flatMap(session => {
    const request = session.confirmRequest
    return isUnresolvedApproval(request) ? [{ session, request }] : []
  })
  const questions = availableQuestions(workspaces)
  const total = approvals.length + questions.length

  if (total === 0) return null

  const Chevron = expanded ? ChevronDown : ChevronRight
  return (
    <section aria-label="待我处理" className="shrink-0 px-4 py-1.5 border-b" style={{ background: 'var(--surface-1)', borderColor: 'var(--border-subtle)' }}>
      <button type="button" className="btn-ghost flex items-center gap-2 text-sm" aria-expanded={expanded} aria-controls={listId} onClick={() => setExpanded(value => !value)}>
        <ShieldAlert aria-hidden="true" size={15} style={{ color: 'var(--amber)' }} />
        待我处理 <span>{total}</span>
        <Chevron aria-hidden="true" size={14} />
      </button>
      <ul id={listId} hidden={!expanded} className="max-h-40 overflow-y-auto">
        {expanded && approvals.map(({ session, request }) => {
          const title = taskTitle(session.messages, session.sessionId)
          const kind = typeof request.summary === 'string' && request.summary.startsWith(PLAN_REVIEW_MARKER) ? '执行计划' : '工具操作'
          const status = request.status === 'sending' ? '等待审批回执' : request.status === 'failed' ? '审批发送失败' : '等待审批'
          return (
            <li key={`approval:${session.sessionId}`}>
              <TaskLink to={`/chat/${encodeURIComponent(session.sessionId)}`} status={`${status} · ${kind}`} title={title} cwd={session.cwd} />
            </li>
          )
        })}
        {expanded && questions.map(({ message, agentName }) => (
          <li key={`question:${message.session_id}:${message.subagent_id}:${message.id}`}>
            <TaskLink
              to={`/chat/${encodeURIComponent(message.session_id)}/subagent/${encodeURIComponent(message.subagent_id)}?question=${message.id}`}
              status="等待答复"
              title={`${agentName} · ${message.content}`}
              cwd={sessions.get(message.session_id)?.cwd}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}
