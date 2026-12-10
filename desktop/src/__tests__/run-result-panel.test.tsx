import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, useLocation } from 'react-router-dom'
import RunResultPanel from '../components/chat/RunResultPanel'
import RecoveryPanel from '../components/chat/RecoveryPanel'
import { api, type TimelineEvent } from '../services/api'
import type { RunRecovery } from '../services/recovery'

const session = vi.hoisted(() => ({ sessionId: 'session-a', recovery: null as RunRecovery | null, isRunning: false }))

vi.mock('../components/session/SessionManager', () => ({ useSession: () => session }))
vi.mock('../services/api', () => ({ api: { getSessionEvents: vi.fn() } }))

const events = vi.mocked(api.getSessionEvents)

function completed(sessionId = 'session-a', runId = 'selected'): RunRecovery {
  return {
    session_id: sessionId, run_id: runId, question: '核对项目', answer: '结果', status: 'finished',
    reason: '', detail: '', journal: [], persisted: true, save_error: '', execution_active: false,
    started: true, failure_code: '', next_action: '',
  }
}

function tool(id: number, runId: string, payload: TimelineEvent['payload']): TimelineEvent {
  return { id, run_id: runId, seq: id, ts: 1, step_id: 0, event_type: 'tool_done', payload }
}

function page(rows: TimelineEvent[], sessionId = 'session-a') {
  return { session_id: sessionId, events: rows, last_id: rows.at(-1)?.id ?? 0, count: rows.length }
}

function open(sessionId = 'session-a') {
  return render(<MemoryRouter><RunResultPanel sessionId={sessionId} /></MemoryRouter>)
}

beforeEach(() => {
  events.mockReset()
  session.recovery = completed()
  session.isRunning = false
})

afterEach(cleanup)

describe('latest run results', () => {
  it('links confirmed writes and command outcomes to exact steps of this run', async () => {
    events.mockResolvedValue(page([
      tool(1, 'previous', { tool_name: 'file_write', result: { status: 'ok', changed: true, path: 'other.txt' } }),
      tool(2, 'selected', { tool_name: 'file_write', result: { status: 'ok', changed: true, path: 'readme.md' } }),
      tool(3, 'selected', { tool_name: 'file_write', error: false, result: { status: 'error', changed: false, path: 'conflict.md' } }),
      tool(4, 'selected', { tool_name: 'shell_exec', error: false, arguments: { command: 'go test ./...' }, result: '[stdout]\nexit_code: 0\nexit_code: 1' }),
    ]))
    open()
    expect(await screen.findByRole('link', { name: 'readme.md' })).toHaveAttribute('href', '/chat/session-a/timeline?run=selected&event=2')
    expect(screen.getByText('退出码 1')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'conflict.md' })).toHaveAttribute('href', '/chat/session-a/timeline?run=selected&event=3')
    expect(screen.queryByText('退出码 0')).not.toBeInTheDocument()
    expect(screen.queryByText('other.txt')).not.toBeInTheDocument()
    expect(events).toHaveBeenCalledWith('session-a', 0, 'main', 'timeline', 'selected')
  })

  it('uses the command exit code even when stdout contains error-like text', async () => {
    events.mockResolvedValue(page([
      tool(7, 'selected', { tool_name: 'shell_exec', arguments: { command: 'npm test' }, result: '[stdout]\n错误: example error in fixture\nexit_code: 0' }),
    ]))
    open()
    const heading = await screen.findByRole('heading', { name: '命令记录' })
    expect(within(heading.parentElement!).getByRole('link', { name: 'npm test' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: '失败的操作' })).not.toBeInTheDocument()
  })

  it('discards a late result after switching sessions', async () => {
    let resolveA: (value: ReturnType<typeof page>) => void = () => {}
    events.mockImplementation(sessionId => sessionId === 'session-a'
      ? new Promise(resolve => { resolveA = resolve })
      : Promise.resolve(page([tool(5, 'selected', { tool_name: 'file_write', result: { status: 'ok', changed: true, path: 'session-b.md' } })], 'session-b')))
    const view = open()
    session.recovery = completed('session-b')
    view.rerender(<MemoryRouter><RunResultPanel sessionId="session-b" /></MemoryRouter>)
    await screen.findByRole('link', { name: 'session-b.md' })
    await act(async () => {
      resolveA(page([tool(2, 'selected', { tool_name: 'file_write', result: { status: 'ok', changed: true, path: 'session-a.md' } })]))
    })
    expect(screen.queryByRole('link', { name: 'session-a.md' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'session-b.md' })).toBeInTheDocument()
  })

  it('can retry a failed evidence request without treating it as an empty result', async () => {
    events.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(page([]))
    open()
    expect(await screen.findByRole('alert')).toHaveTextContent('执行记录暂时无法读取')
    fireEvent.click(screen.getByRole('button', { name: '重试读取' }))
    await screen.findByText('本次没有可用于核对的文件写入、命令或失败记录。')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

function Location() {
  const location = useLocation()
  return <output>{location.pathname}{location.search}</output>
}

describe('run recovery', () => {
  it('opens the execution history of the failed run', async () => {
    session.recovery = { ...completed(), status: 'failed' }
    render(<MemoryRouter><RecoveryPanel /><Location /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: '核对已执行步骤' }))
    expect(await screen.findByText('/chat/session-a/timeline?run=selected')).toBeInTheDocument()
  })

  it('does not report a running task as failed', () => {
    session.recovery = { ...completed(), status: 'running', execution_active: true }
    render(<MemoryRouter><RecoveryPanel /></MemoryRouter>)
    expect(screen.queryByText('任务执行失败')).not.toBeInTheDocument()
  })
})
