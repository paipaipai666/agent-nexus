import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { Link, MemoryRouter, useLocation } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AppShell from '../components/layout/AppShell'
import SessionProvider, { useSession } from '../components/session/SessionProvider'
import { useCollaborationStore } from '../services/collaborationStore'
import { wsPool } from '../services/ws'

vi.mock('../components/layout/Sidebar', () => ({ default: () => null }))
vi.mock('../components/layout/StatusBar', () => ({ default: () => null }))
vi.mock('../components/titlebar/Titlebar', () => ({ default: () => null }))
vi.mock('../components/palette/CommandPalette', () => ({ default: () => null }))
vi.mock('../components/BackendRecoveryBanner', () => ({ default: () => null }))

function CurrentPage() {
  const { pathname, search, hash, state } = useLocation()
  const { setSessionId } = useSession()
  return (
    <>
      <output aria-label="页面路径">{pathname}{search}{hash}</output>
      {state?.resumeChat && <output aria-label="恢复当前新会话">已恢复</output>}
      <Link to="/settings">打开设置</Link>
      <button onClick={() => setSessionId('s1')}>打开对话一</button>
      <button onClick={() => setSessionId('s2')}>打开对话二</button>
    </>
  )
}

function renderShell(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <SessionProvider><AppShell><CurrentPage /></AppShell></SessionProvider>
    </MemoryRouter>,
  )
}

describe('settings return to chat', () => {
  it('returns to the exact timeline after opening more than one settings page', () => {
    const original = '/chat/s1/subagent/child1/timeline?run=r1#tool-call'
    renderShell(original)
    fireEvent.click(screen.getByRole('link', { name: '打开设置' }))
    fireEvent.click(screen.getByRole('link', { name: '用量统计' }))
    expect(screen.getByLabelText('页面路径')).toHaveTextContent('/settings/stats')

    fireEvent.click(screen.getByRole('button', { name: /返回聊天/ }))
    expect(screen.getByLabelText('页面路径')).toHaveTextContent(original)
  })

  it('returns to the current new chat using Escape', () => {
    renderShell('/')
    fireEvent.click(screen.getByRole('link', { name: '打开设置' }))
    fireEvent.keyDown(window, { key: 'Escape' })

    expect(screen.getByLabelText('页面路径')).toHaveTextContent('/')
    expect(screen.getByLabelText('恢复当前新会话')).toHaveTextContent('已恢复')
  })

  it('uses the ordinary chat entry when settings is opened directly', () => {
    renderShell('/settings')
    fireEvent.click(screen.getByRole('button', { name: /返回聊天/ }))

    expect(screen.getByLabelText('页面路径')).toHaveTextContent('/')
    expect(screen.queryByLabelText('恢复当前新会话')).not.toBeInTheDocument()
  })
})

class TestSocket {
  static OPEN = 1
  static CONNECTING = 0
  static CLOSED = 3
  static instances: TestSocket[] = []
  readyState = TestSocket.CONNECTING
  onopen: (() => void) | null = null
  onmessage: ((event: { data: string }) => void) | null = null
  send = vi.fn()
  constructor() { TestSocket.instances.push(this) }
  close() { this.readyState = TestSocket.CLOSED }
  open() { this.readyState = TestSocket.OPEN; this.onopen?.() }
  receive(data: unknown) { this.onmessage?.({ data: JSON.stringify(data) }) }
}

describe('global pending work', () => {
  afterEach(() => {
    cleanup()
    wsPool.disconnectAll()
    useCollaborationStore.setState({ sessions: {} })
    TestSocket.instances = []
    vi.unstubAllGlobals()
  })

  it('keeps visited approvals available in settings until resolved and links to the affected chat', async () => {
    vi.stubGlobal('WebSocket', TestSocket)
    renderShell('/chat/s1')
    fireEvent.click(screen.getByRole('button', { name: '打开对话一' }))
    const socket = TestSocket.instances[0]
    await act(async () => {
      socket.open()
      socket.receive({ type: 'run_started', run_id: 'r1', seq: 0 })
      socket.receive({ type: 'confirm_request', run_id: 'r1', confirmation_id: 'c1', summary: 'write file', expires_at: Date.now() + 300000 })
    })

    fireEvent.click(screen.getByRole('button', { name: '打开对话一' }))
    fireEvent.click(screen.getByRole('button', { name: '打开对话二' }))
    fireEvent.click(screen.getByRole('link', { name: '打开设置' }))
    const pending = screen.getByRole('region', { name: '待我处理' })
    fireEvent.click(within(pending).getByRole('button', { name: '待我处理 1' }))
    const approval = within(pending).getByRole('link', { name: /等待审批/ })
    fireEvent.click(approval)
    expect(screen.getByLabelText('页面路径')).toHaveTextContent('/chat/s1')

    await act(async () => {
      socket.receive({ type: 'confirm_result', run_id: 'r1', confirmation_id: 'other', status: 'accepted' })
    })
    expect(screen.getByRole('region', { name: '待我处理' })).toBeInTheDocument()
    await act(async () => {
      socket.receive({ type: 'confirm_result', run_id: 'r1', confirmation_id: 'c1', status: 'accepted' })
    })
    expect(screen.queryByRole('region', { name: '待我处理' })).not.toBeInTheDocument()
  })

  it('shows an open child question only when its current attempt can receive a reply', async () => {
    vi.stubGlobal('WebSocket', TestSocket)
    renderShell('/chat/s1')
    fireEvent.click(screen.getByRole('button', { name: '打开对话一' }))
    const socket = TestSocket.instances[0]
    fireEvent.click(screen.getByRole('link', { name: '打开设置' }))

    const question = {
      id: 7, session_id: 's1', run_id: 'r1', request_id: 'ask-7', subagent_id: 'child-1', child_run_id: 'attempt-1',
      sender: 'child-1', recipient: 'parent', kind: 'question', content: '要读取哪个测试文件？', delivery: 'applied',
      step_id: 1, question_state: 'open', reason: '', revision: 1, ts: 1,
    }
    const event = { type: 'subagent_event', kind: 'communication', run_id: 'r1', name: '文件检查', subagent_id: 'child-1', status: 'waiting', waiting_questions: 1 }
    await act(async () => {
      socket.open()
      socket.receive({ ...event, seq: 1, ts: 1, messages: [question] })
    })
    expect(screen.queryByRole('region', { name: '待我处理' })).not.toBeInTheDocument()

    await act(async () => {
      socket.receive({ ...event, seq: 2, ts: 2, collaborative: true, child_run_id: 'attempt-2', messages: [] })
    })
    expect(screen.queryByRole('region', { name: '待我处理' })).not.toBeInTheDocument()

    await act(async () => {
      socket.receive({ ...event, seq: 3, ts: 3, collaborative: true, child_run_id: 'attempt-1', messages: [question] })
    })
    const pending = screen.getByRole('region', { name: '待我处理' })
    fireEvent.click(within(pending).getByRole('button', { name: '待我处理 1' }))
    fireEvent.click(within(pending).getByRole('link', { name: /等待答复.*要读取哪个测试文件/ }))
    expect(screen.getByLabelText('页面路径')).toHaveTextContent('/chat/s1/subagent/child-1?question=7')

    await act(async () => {
      socket.receive({ ...event, seq: 4, ts: 4, collaborative: true, child_run_id: 'attempt-1', waiting_questions: 0, messages: [{ ...question, revision: 2, question_state: 'expired' }] })
    })
    expect(screen.queryByRole('region', { name: '待我处理' })).not.toBeInTheDocument()
  })
})
