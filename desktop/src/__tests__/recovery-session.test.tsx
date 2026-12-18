import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import SessionManager, { useSession } from '../components/session/SessionManager'
import { wsPool } from '../services/ws'
import { api } from '../services/api'

class Socket {
  static OPEN = 1
  static CONNECTING = 0
  static CLOSED = 3
  static instances: Socket[] = []
  readyState = Socket.CONNECTING
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: ((event: { data: string }) => void) | null = null
  send = vi.fn()
  close() { this.readyState = Socket.CLOSED }
  constructor(public url: string) { Socket.instances.push(this) }
  receive(data: unknown) { this.onmessage?.({ data: JSON.stringify(data) }) }
  open() { this.readyState = Socket.OPEN; this.onopen?.() }
}

let latest: ReturnType<typeof useSession>
function Probe() {
  const session = useSession()
  latest = session
  return <>
    <button onClick={() => session.setSessionId('pending-session')}>activate</button>
    <button onClick={() => session.sendMessage('original prompt', [{ path: 'D:/note.txt', name: 'note.txt', size: 7, mime: 'text/plain' }])}>send</button>
    <button onClick={session.cancelRun}>stop</button>
    <button onClick={() => session.confirmToolCall(true)}>approve</button>
  </>
}

beforeEach(() => {
  localStorage.clear()
  vi.useFakeTimers()
  Socket.instances = []
  vi.stubGlobal('WebSocket', Socket)
})
afterEach(() => {
  cleanup()
  wsPool.disconnectAll()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('does not claim execution before a disconnected send is acknowledged', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { screen.getByText('send').click() })
  expect(latest.isRunning).toBe(false)
  await act(async () => { vi.advanceTimersByTime(15000) })
  await act(async () => { Socket.instances[0].open(); vi.advanceTimersByTime(100) })
  expect(Socket.instances[0].send.mock.calls).toEqual([])
})

it('retains the interrupted task outcome and unsaved answer through a remount', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click(); })
  await act(async () => { Socket.instances[0].open(); screen.getByText('send').click() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'run_started', run_id: 'partial-run', seq: 0 })
    Socket.instances[0].receive({ type: 'error', run_id: 'partial-run', session_id: 'pending-session', question: 'original prompt', status: 'interrupted', answer: 'retained output', reason: 'client_disconnected', journal: ['tool done: file_write -> saved'], persisted: false, execution_active: false, seq: 1 })
    Socket.instances[0].receive({ type: 'save_failed', run_id: 'partial-run', status: 'interrupted', persisted: false, save_error: 'disk full', seq: 2 })
  })
  expect(latest.recovery?.reason).toBe('client_disconnected')
  expect(latest.recovery?.answer).toBe('retained output')
  cleanup()
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  expect(latest.recovery?.answer).toBe('retained output')
  expect(latest.recovery?.save_error).toBe('disk full')
})

it.each([
  { completion: { persisted: false, save_error: 'disk full' }, persisted: false, saveError: 'disk full' },
  { completion: {}, persisted: false, saveError: 'disk full' },
  { completion: { persisted: true }, persisted: true, saveError: '' },
])('uses the completion receipt to update saved status when present', async ({ completion, persisted, saveError }) => {
  vi.spyOn(api, 'getSessionRecovery').mockResolvedValue({ recovery: null })
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { Socket.instances[0].open() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'run_started', run_id: 'finished-run', seq: 0 })
    Socket.instances[0].receive({ type: 'answer', run_id: 'finished-run', session_id: 'pending-session', question: 'original prompt', status: 'finished', answer: 'retained output', content: 'retained output', persisted: false, save_error: 'disk full', seq: 1 })
    Socket.instances[0].receive({ type: 'done', run_id: 'finished-run', seq: 2, ...completion })
  })
  expect(latest.recovery).toMatchObject({ persisted, save_error: saveError })
  expect(latest.isRunning).toBe(false)
})

it('cancels an unsent prompt without waiting for a run id or sending after reconnect', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { screen.getByText('send').click() })
  await act(async () => { screen.getByText('stop').click() })
  expect(latest.pendingSubmission).toBe(null)
  await act(async () => { Socket.instances[0].open(); vi.advanceTimersByTime(20000) })
  expect(Socket.instances[0].send.mock.calls).toEqual([])
  expect(latest.messages[0].content).toBe('original prompt')
})

it('keeps approval visible until its matching acknowledgement and exposes expiry', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { Socket.instances[0].open() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'run_started', run_id: 'confirm-run', seq: 0 })
    Socket.instances[0].receive({ type: 'confirm_request', run_id: 'confirm-run', confirmation_id: 'confirm-one', summary: 'write file', timeout_sec: 120 })
  })
  expect(latest.confirmRequest?.status).toBe('awaiting')
  await act(async () => { screen.getByText('approve').click() })
  expect(latest.confirmRequest).toMatchObject({ summary: 'write file', status: 'sending' })
  await act(async () => { Socket.instances[0].receive({ type: 'confirm_result', run_id: 'confirm-run', confirmation_id: 'confirm-one', status: 'accepted' }) })
  expect(latest.confirmRequest).toBe(null)
  await act(async () => {
    Socket.instances[0].receive({ type: 'confirm_request', run_id: 'confirm-run', confirmation_id: 'confirm-two', summary: 'second write', expires_at: Date.now() + 300000 })
    Socket.instances[0].receive({ type: 'confirm_timeout', run_id: 'confirm-run', confirmation_id: 'confirm-two' })
  })
  expect(latest.getSessionState('pending-session')?.confirmRequest?.status).toBe('timed-out')
  await act(async () => {
    Socket.instances[0].receive({ type: 'confirm_request', run_id: 'confirm-run', confirmation_id: 'confirm-three', summary: 'third write', expires_at: Date.now() + 120000 })
    Socket.instances[0].receive({ type: 'confirm_result', run_id: 'confirm-run', confirmation_id: 'confirm-three', status: 'rejected', approved: false })
  })
  expect(latest.confirmRequest).toBe(null)
})

it('keeps a newer approval pending when an old timeout arrives', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  const ws = Socket.instances[0]
  await act(async () => {
    ws.receive({ type: 'run_started', run_id: 'approval' })
    ws.receive({ type: 'confirm_request', run_id: 'approval', confirmation_id: 'new', timeout_sec: 10 })
    ws.receive({ type: 'confirm_timeout', run_id: 'approval', confirmation_id: 'old' })
  })
  expect(latest.getSessionState('pending-session')?.pendingConfirm).toBe(true)
  expect(latest.messages).toHaveLength(0)
  await act(async () => { vi.advanceTimersByTime(10000) })
  expect(latest.confirmRequest?.status).toBe('timed-out')
})

it('dispatches a queued follow-up only to its original session and releases subscriptions on unmount', async () => {
  vi.spyOn(api, 'getSessionRecovery').mockResolvedValue({ recovery: null })
  const view = render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  const first = Socket.instances[0]
  await act(async () => {
    first.open()
    first.receive({ type: 'run_started', run_id: 'first' })
    latest.queueMessage('follow up')
    latest.activateSession('other')
  })
  const other = Socket.instances[1]
  await act(async () => {
    other.open()
    first.receive({ type: 'done', run_id: 'first' })
  })
  await act(async () => { vi.advanceTimersByTime(1) })
  expect(first.send).toHaveBeenCalledTimes(1)
  expect(JSON.parse(first.send.mock.calls[0][0]).content).toBe('follow up')
  expect(other.send).not.toHaveBeenCalled()
  view.unmount()
  expect(wsPool.hasConnection('other')).toBe(false)
  expect(wsPool.hasConnection('pending-session')).toBe(false)
})

it('keeps the original prompt when the provider is not configured', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { Socket.instances[0].open(); screen.getByText('send').click() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'submission_rejected', client_message_id: latest.pendingSubmission?.id, code: 'provider_not_configured', message: '尚未配置模型提供商', action: '打开设置添加提供商与密钥，然后重新发送这条消息。' })
  })
  expect(latest.pendingSubmission).toMatchObject({ phase: 'rejected', code: 'provider_not_configured', message: '尚未配置模型提供商' })
  expect(latest.messages.map(message => message.content)).toContain('original prompt')
})

it('writes a rejection without a matching submission into the transcript', async () => {
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { Socket.instances[0].open(); screen.getByText('send').click() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'submission_rejected', client_message_id: 'someone-else', message: '任务未能开始，请检查恢复记录。' })
  })
  expect(latest.messages.filter(message => message.role === 'system').map(message => message.content)).toEqual(['任务未能开始，请检查恢复记录。'])
  expect(latest.pendingSubmission).toMatchObject({ phase: 'waiting_ack' })
})

it('ignores a late retry-save response once a new turn has started', async () => {
  vi.spyOn(api, 'getSessionRecovery').mockResolvedValue({ recovery: null })
  let resolveSave!: (value: unknown) => void
  vi.spyOn(api, 'retryRunSave').mockReturnValue(new Promise(resolve => { resolveSave = resolve }))
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  const ws = Socket.instances[0]
  const previous = { run_id: 'previous', session_id: 'pending-session', status: 'finished', question: 'old', answer: 'old answer', persisted: false }
  await act(async () => {
    ws.open()
    ws.receive({ type: 'run_started', run_id: 'previous' })
    ws.receive({ type: 'answer', ...previous, content: previous.answer })
    ws.receive({ type: 'done', run_id: 'previous' })
  })
  await act(async () => {
    latest.retrySave()
    ws.receive({ type: 'run_started', run_id: 'current' })
    resolveSave({ ...previous, persisted: true })
  })
  expect(latest.currentRunId).toBe('current')
  expect(latest.isRunning).toBe(true)
})

it('replaces a partial streamed answer with the recovered final answer', async () => {
  const recovery = vi.spyOn(api, 'getSessionRecovery').mockResolvedValue({ recovery: null })
  render(<SessionManager><Probe /></SessionManager>)
  await act(async () => { screen.getByText('activate').click() })
  await act(async () => { Socket.instances[0].open(); screen.getByText('send').click() })
  await act(async () => {
    Socket.instances[0].receive({ type: 'run_started', run_id: 'recover-final', seq: 0 })
    Socket.instances[0].receive({ type: 'token', run_id: 'recover-final', content: 'partial', seq: 1 })
  })
  recovery.mockResolvedValue({ recovery: { run_id: 'recover-final', session_id: 'pending-session', question: 'original prompt', status: 'finished', answer: 'complete recovered answer', persisted: true, execution_active: false } })
  await act(async () => { latest.refreshRecovery(); await Promise.resolve() })
  expect(latest.messages.filter(message => message.role === 'assistant').map(message => message.content)).toEqual(['complete recovered answer'])
  expect(latest.isRunning).toBe(false)
})
