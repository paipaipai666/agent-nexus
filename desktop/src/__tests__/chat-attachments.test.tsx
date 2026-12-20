import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, act, waitFor, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Routes, Route } from 'react-router-dom'
import { useEffect } from 'react'

class MockWebSocket {
  static OPEN = 1
  static CONNECTING = 0
  static CLOSED = 3
  static instances: MockWebSocket[] = []

  readyState = MockWebSocket.OPEN
  onopen: ((ev: Event) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  send = vi.fn()
  close = vi.fn()

  constructor(public url: string) {
    MockWebSocket.instances.push(this)
    setTimeout(() => this.onopen?.(new Event('open')), 0)
  }

  _receive(data: any) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(data) }))
  }
}

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms))

function messageInput() {
  const element = screen.getByRole('textbox', { name: '消息输入' })
  if (!(element instanceof HTMLTextAreaElement)) throw new Error('消息输入必须是文本框')
  return element
}

const apiOverrides: Record<string, (...args: any[]) => Promise<any>> = {}

vi.mock('../services/api', () => {
  const api = new Proxy({}, {
    get: (_t, prop: string) => (...args: any[]) => {
      if (apiOverrides[prop]) return apiOverrides[prop](...args)
      return Promise.resolve({})
    },
  })
  return {
    api,
    mimeForPath: (p: string) => (p.toLowerCase().endsWith('.png') ? 'image/png' : 'application/octet-stream'),
    humanSize: (n: number) => `${n} B`,
  }
})

function mockBridge(overrides: Record<string, any> = {}) {
  window.electronAPI = {
    minimize: vi.fn(), maximize: vi.fn(), close: vi.fn(),
    pickDirectory: vi.fn(),
    getProjects: vi.fn(), addProject: vi.fn(), removeProject: vi.fn(), setLastProject: vi.fn(),
    pickFiles: vi.fn().mockResolvedValue(null),
    statFiles: vi.fn().mockResolvedValue([]),
    getPathForFile: vi.fn().mockReturnValue(''),
    getBackendStatus: vi.fn().mockResolvedValue({ ready: true, port: 0 }),
    ...overrides,
  } as any
}

interface ProbeState {
  messages: Array<{ role: string; content: string }>
  isRunning: boolean
}

function makeProbe(useSession: typeof import('../components/session/SessionManager').useSession, probe: ProbeState) {
  return function Probe() {
    const s = useSession()
    useEffect(() => { probe.messages = s.messages as ProbeState['messages'] }, [s.messages])
    useEffect(() => { probe.isRunning = s.isRunning }, [s.isRunning])
    return (
      <button data-testid="send-warmup" onClick={() => s.sendMessage('warmup')}>
        warmup
      </button>
    )
  }
}

function sentPayloads(): Array<Record<string, any>> {
  return MockWebSocket.instances.flatMap(ws =>
    ws.send.mock.calls.map(c => JSON.parse(c[0] as string)),
  )
}

function lastWs(): MockWebSocket {
  return MockWebSocket.instances[MockWebSocket.instances.length - 1]
}

async function renderChat(path: string, probe: ProbeState) {
  const smMod = await import('../components/session/SessionManager')
  const { default: ChatPage } = await import('../pages/ChatPage')
  const Probe = makeProbe(smMod.useSession, probe)
  render(
    <smMod.default>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/" element={<ChatPage />} />
          <Route path="/chat/:sessionId" element={<ChatPage />} />
          <Route path="/settings" element={<p>preferences</p>} />
        </Routes>
        <Link to="/settings">settings</Link>
        <Probe />
        <Link to="/chat/history-a">open a</Link>
        <Link to="/chat/history-b">open b</Link>
      </MemoryRouter>
    </smMod.default>,
  )
}

beforeEach(() => {
  vi.resetModules()
  MockWebSocket.instances = []
  ;(global as any).WebSocket = MockWebSocket
  ;(Element.prototype as any).scrollIntoView = vi.fn()
  for (const k of Object.keys(apiOverrides)) delete apiOverrides[k]
  apiOverrides.getRuntimeStatus = async () => ({
    model_id: 'test/model', ctx_max: 10000, stm_tokens: 0, step_count: 0, skill_id: null,
    total_usage: { input_tokens: 0, output_tokens: 0 }, context_usage: null, compaction: null,
  })
})

afterEach(() => {
  cleanup()
  delete window.electronAPI
  vi.unstubAllGlobals()
})

describe('ChatPage streaming feedback', () => {
  it.each([
    ['production', false],
    ['production', true],
    ['mygo', false],
    ['mygo', true],
  ] as const)('keeps %s running feedback with reduced motion %s', async (mode, reduced) => {
    vi.stubEnv('MODE', mode)
    vi.stubEnv('ELECTRON', mode === 'production' ? '1' : undefined)
    const media = window.matchMedia('(prefers-reduced-motion: reduce)')
    vi.stubGlobal('matchMedia', (query: string) => ({ ...media, matches: reduced && query.includes('prefers-reduced-motion') }))
    vi.doMock('border-beam', () => ({
      BorderBeam: ({ children, active, size }: import('border-beam').BorderBeamProps) => (
        <div data-size={size} data-active={active}>{children}</div>
      ),
    }))
    try {
      mockBridge()
      apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'live', restored: true })
      apiOverrides.listSessionHistory = vi.fn().mockResolvedValue({ messages: [] })
      await renderChat('/chat/live', { messages: [], isRunning: false })
      await waitFor(() => expect(apiOverrides.listSessionHistory).toHaveBeenCalled())
      const heading = screen.getByText('今天要完成什么？')
      expect(heading.style.animationIterationCount).toBe('1')
      expect(heading.style.animationDuration).toBe('2s')
      const input = messageInput()
      const checkFeedback = (running: boolean) => {
        expect(messageInput()).toBe(input)
        const beam = input.closest('[data-size]')
        const pulse = input.closest('[data-attachment-drop]')?.parentElement?.querySelector('[aria-hidden="true"].animate-pulse')
        expect(beam).toBeNull()
        if (running && !reduced) expect(pulse).toHaveClass('pointer-events-none')
        else expect(pulse).toBeNull()
      }
      checkFeedback(false)
      await userEvent.click(screen.getByTestId('send-warmup'))
      await act(async () => lastWs()._receive({ type: 'run_started', run_id: 'first' }))
      expect(messageInput()).toHaveAttribute('aria-busy', 'true')
      checkFeedback(true)
      await act(async () => {
        lastWs()._receive({ type: 'token', run_id: 'first', seq: 1, content: 'hello' })
        lastWs()._receive({ type: 'done', session_id: 'live', run_id: 'first' })
      })
      checkFeedback(false)
      expect(screen.getByTestId('chat-scroll')).toHaveTextContent('hello')
    } finally {
      vi.doUnmock('border-beam')
      vi.unstubAllEnvs()
    }
  })
})

describe('ChatPage history', () => {
  it('mounts cached answers only after a successful restore and keeps all previously loaded pages', async () => {
    const markdown = await vi.importActual<typeof import('react-markdown')>('react-markdown')
    const parse = vi.fn(markdown.default)
    vi.doMock('react-markdown', () => ({ default: parse }))
    try {
      const restored = { session_id: 'history-a', restored: true }
      apiOverrides.restoreSession = vi.fn().mockResolvedValueOnce(restored)
        .mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(restored)
      apiOverrides.listSessionHistory = vi.fn()
        .mockResolvedValueOnce({ messages: [{ id: '2', role: 'assistant', content: 'last' }], has_more: true, before_id: '2' })
        .mockResolvedValueOnce({ messages: [{ id: '1', role: 'assistant', content: 'first' }] })
      await renderChat('/chat/history-a', { messages: [], isRunning: false })
      await userEvent.click(await screen.findByRole('button', { name: '加载更早的消息' }))
      await screen.findByText('first')
      await userEvent.click(screen.getByText('settings'))
      await screen.findByText('preferences')
      parse.mockClear()
      await userEvent.click(screen.getByText('open a'))
      const retry = await screen.findByRole('button', { name: '重试恢复会话' })
      expect(parse).not.toHaveBeenCalled()
      expect(screen.queryByText('last')).toBeNull()
      await userEvent.click(retry)
      expect(await screen.findByText('last')).toBeVisible()
      expect(parse.mock.calls.map(([props]) => props?.children)).toEqual(['first', 'last'])
      expect(apiOverrides.listSessionHistory).toHaveBeenCalledTimes(2)
    } finally {
      vi.doUnmock('react-markdown')
    }
  })

  it('does not revisit an unchanged answer when prepending an older page', async () => {
    const unwrap = vi.fn((answer: string) => answer)
    vi.doMock('../utils/unwrapAnswer', () => ({ unwrapStreamingAnswer: unwrap }))
    try {
      apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'paged', restored: true })
      apiOverrides.listSessionHistory = vi.fn()
        .mockResolvedValueOnce({ messages: [{ id: '2', role: 'assistant', content: 'newer' }], has_more: true, before_id: '2' })
        .mockResolvedValueOnce({ messages: [{ id: '1', role: 'assistant', content: 'older' }] })
      await renderChat('/chat/paged', { messages: [], isRunning: false })
      await screen.findByText('newer')
      unwrap.mockClear()
      await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
      await screen.findByText('older')
      expect(unwrap.mock.calls).toEqual([['older']])
    } finally {
      vi.doUnmock('../utils/unwrapAnswer')
    }
  })
  it.each(['production', 'mygo'])('parses only new %s history rows and still formats changing answers', async mode => {
    vi.stubEnv('MODE', mode)
    vi.stubEnv('ELECTRON', mode === 'production' ? '1' : undefined)
    const markdown = await vi.importActual<typeof import('react-markdown')>('react-markdown')
    const parse = vi.fn(markdown.default)
    vi.doMock('react-markdown', () => ({ default: parse }))
    try {
      apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'paged', restored: true })
      apiOverrides.listSessionHistory = vi.fn()
        .mockResolvedValueOnce({ messages: [{ id: '2', role: 'assistant', content: '~~recent~~' }], has_more: true, before_id: '2' })
        .mockResolvedValueOnce({ messages: [{ id: '1', role: 'assistant', content: '**earlier**' }] })
      await renderChat('/chat/paged', { messages: [], isRunning: false })
      expect((await screen.findByText('recent')).tagName).toBe('DEL')
      parse.mockClear()
      await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
      expect((await screen.findByText('earlier')).tagName).toBe('STRONG')
      expect(parse.mock.calls.map(([props]) => props?.children)).toEqual(['**earlier**'])
      await userEvent.click(screen.getByTestId('send-warmup'))
      await act(async () => {
        lastWs()._receive({ type: 'run_started', run_id: 'live' })
        lastWs()._receive({ type: 'token', run_id: 'live', content: 'live' })
      })
      expect(await screen.findByText('live')).toBeVisible()
      await act(async () => lastWs()._receive({ type: 'token', run_id: 'live', content: ' **update**' }))
      expect((await screen.findByText('update')).tagName).toBe('STRONG')
      expect(screen.getByText('recent')).toBeVisible()
    } finally {
      vi.doUnmock('react-markdown')
      vi.unstubAllEnvs()
    }
  })
  it('accepts native path drops only over the composer and unsubscribes on unmount', async () => {
    let drop!: (event: { paths: string[]; x: number; y: number }) => void
    const unsubscribe = vi.fn()
    const statFiles = vi.fn().mockResolvedValue([{ path: 'D:\\files\\a.png', ok: true, size: 42 }])
    mockBridge({ onFileDrop: (fn: typeof drop) => { drop = fn; return unsubscribe }, statFiles })
    await renderChat('/', { messages: [], isRunning: false })
    const input = messageInput()
    const target = vi.fn().mockReturnValueOnce(document.body).mockReturnValue(input)
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: target })
    try {
      const event = { paths: ['D:\\files\\a.png'], x: 50, y: 60 }
      drop(event)
      expect(statFiles).not.toHaveBeenCalled()
      await act(async () => drop(event))
      expect(await screen.findByRole('button', { name: '移除附件 a.png' })).toBeInTheDocument()
      cleanup()
      expect(unsubscribe).toHaveBeenCalled()
    } finally {
      Reflect.deleteProperty(document, 'elementFromPoint')
    }
  })

  it('isolates checkpoint actions and late replies across routes', async () => {
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    let finishStatus!: (value: unknown) => void
    let finishLog!: (value: unknown) => void
    apiOverrides.getVersionStatus = vi.fn()
      .mockImplementationOnce(() => new Promise(resolve => { finishStatus = resolve }))
      .mockResolvedValue({ session_id: 'history-b', head: { id: 'b-head' }, can_undo: false })
    apiOverrides.getVersionLog = vi.fn((sid: string) => sid === 'history-a'
      ? new Promise(resolve => { finishLog = resolve })
      : Promise.resolve({ checkpoints: [{ id: 'b-head', question: 'B question' }] }))
    await renderChat('/chat/history-a', { messages: [], isRunning: false })
    await waitFor(() => expect(apiOverrides.getVersionStatus).toHaveBeenCalled())
    await userEvent.click(screen.getByRole('button', { name: '检查点' }))
    await userEvent.click(screen.getByText('open b'))
    await screen.findByText(/检查点：b-head/)
    await act(async () => {
      finishLog({ checkpoints: [{ id: 'a-head', question: 'A question' }] })
      finishStatus({ session_id: 'history-a', head: { id: 'a-head' }, can_undo: true })
    })
    expect(screen.queryByText('A question')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '关闭检查点' })).not.toBeInTheDocument()
    expect(screen.getByText(/检查点：b-head/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '撤销' })).toBeDisabled()
  }, 15000)

  it('reloads history and keeps the new session usable while an old undo finishes', async () => {
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    apiOverrides.getVersionStatus = vi.fn(async session_id => ({ session_id, can_undo: true, can_redo: true }))
    apiOverrides.listSessionHistory = vi.fn(async () => ({ messages: [] }))
    let finish!: () => void
    apiOverrides.versionUndo = vi.fn(() => new Promise(resolve => { finish = () => resolve({ checkpoint: { id: 'old' } }) }))
    apiOverrides.versionRedo = vi.fn().mockResolvedValue({ checkpoint: { id: 'new' } })
    await renderChat('/chat/history-a', { messages: [], isRunning: false })
    await waitFor(() => expect(screen.getByRole('button', { name: '撤销' })).toBeEnabled())
    await userEvent.click(screen.getByRole('button', { name: '撤销' }))
    expect(apiOverrides.versionUndo).toHaveBeenCalledWith('history-a')
    await userEvent.click(screen.getByText('open b'))
    await waitFor(() => expect(screen.getByRole('button', { name: '重做' })).toBeEnabled())
    await userEvent.click(screen.getByRole('button', { name: '重做' }))
    await waitFor(() => expect(apiOverrides.versionRedo).toHaveBeenCalledWith('history-b'))
    await act(async () => finish())
    const calls = vi.mocked(apiOverrides.listSessionHistory).mock.calls.map(args => args[1])
    expect(calls).toEqual(['history-a', 'history-b', 'history-b'])
  }, 15000)

  it('does not append a delayed slash command response to another session', async () => {
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    let finish!: (value: unknown) => void
    apiOverrides.getVersionLog = vi.fn((_sid: string, limit: number) => limit === 10
      ? new Promise(resolve => { finish = resolve })
      : Promise.resolve({ checkpoints: [] }))
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/history-a', probe)
    await waitFor(() => expect(apiOverrides.restoreSession).toHaveBeenCalledWith('history-a'))
    await userEvent.type(messageInput(), '/log{Escape}{Enter}')
    await waitFor(() => expect(finish).toBeDefined())
    await userEvent.click(screen.getByText('open b'))
    await waitFor(() => expect(apiOverrides.restoreSession).toHaveBeenCalledWith('history-b'))
    await act(async () => finish({ checkpoints: [{ id: 'old', question: 'old session question' }] }))
    expect(probe.messages.some(message => message.content.includes('old session question'))).toBe(false)
  }, 15000)
  it('prepends a delayed first page without dropping a live step, a repeated question or the cursor', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'live', restored: true })
    let finish!: (page: unknown) => void
    apiOverrides.listSessionHistory = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ messages: [{ id: '1', role: 'user', content: 'first' }] })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/live', probe)
    await waitFor(() => expect(apiOverrides.listSessionHistory).toHaveBeenCalled())
    await userEvent.click(screen.getByTestId('send-warmup'))
    await act(async () => {
      lastWs()._receive({ type: 'run_started', run_id: 'current' })
      lastWs()._receive({ type: 'token', run_id: 'current', content: 'draft' })
      finish({ messages: [
        { id: '2', role: 'user', content: 'warmup', ts: 1700000000 },
        { id: '3', role: 'assistant', content: 'prior', ts: 1700000001 },
      ], has_more: true, before_id: '2' })
    })
    expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'prior', 'warmup', 'draft'])
    expect(probe.messages[1].role).toBe('assistant')
    await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
    await waitFor(() => expect(probe.messages.map(m => m.content)).toEqual(['first', 'warmup', 'prior', 'warmup', 'draft']))
    expect(probe.isRunning).toBe(true)
  }, 15000)

  it('retries the first page, merging just the already persisted live turn even for identical prompts and answers', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'overlap', restored: true })
    const history = vi.fn().mockRejectedValueOnce(new Error('offline'))
    apiOverrides.listSessionHistory = history
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/overlap', probe)
    await screen.findByText(/加载会话历史失败/)
    await userEvent.click(screen.getByTestId('send-warmup'))
    await act(async () => {
      lastWs()._receive({ type: 'run_started', run_id: 'current' })
      lastWs()._receive({ type: 'answer', run_id: 'current', content: 'same' })
      lastWs()._receive({ type: 'done', run_id: 'current', persisted: true })
    })
    const ts = Date.now() / 1000
    history.mockResolvedValueOnce({ messages: [
      { id: '3', role: 'user', content: 'warmup', ts: ts - 100 },
      { id: '4', role: 'assistant', content: 'same', ts: ts - 100 },
      { id: '5', role: 'user', content: 'warmup', ts },
      { id: '6', role: 'assistant', content: 'same', ts },
    ], has_more: true, before_id: '3' })
    await userEvent.click(screen.getByRole('button', { name: '重试加载会话历史' }))
    await waitFor(() => expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'same', 'warmup', 'same']))
    expect(screen.queryByText(/加载会话历史失败/)).toBeNull()
    expect(screen.getByRole('button', { name: '加载更早的消息' })).toBeInTheDocument()
    expect(apiOverrides.restoreSession).toHaveBeenCalledTimes(1)
  }, 15000)

  it('applies a reaction to the correct earlier user across multiple pages and keeps tool order', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'reaction', restored: true })
    apiOverrides.listSessionHistory = vi.fn()
      .mockResolvedValueOnce({ messages: [
        { id: '4', role: 'tool', content: 'Action: express_reaction[{"reaction":"like"}]' },
        { id: '5', role: 'assistant', content: 'answer' },
        { id: '6', role: 'user', content: 'next' },
      ], has_more: true, before_id: '4' })
      .mockResolvedValueOnce({ messages: [
        { id: '3', role: 'tool', content: 'Action: read[{}]\nObservation: second' },
      ], has_more: true, before_id: '3' })
      .mockResolvedValueOnce({ messages: [
        { id: '1', role: 'user', content: 'older' },
        { id: '2', role: 'tool', content: 'Action: read[{}]\nObservation: first' },
      ] })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/reaction', probe)
    await userEvent.click(await screen.findByRole('button', { name: '加载更早的消息' }))
    await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
    expect(probe.messages.map(m => m.content)).toEqual(['older', 'first', 'second', 'answer', 'next'])
    expect(probe.messages[0]).toMatchObject({ reaction: { emoji: '👍' } })
    expect(probe.messages[4]).not.toHaveProperty('reaction')
  }, 15000)

  it('refetches an interrupted first page when switching back to a session with a local message', async () => {
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    let finish!: (page: unknown) => void
    const history = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ messages: [{ id: '1', role: 'user', content: 'session b' }] })
      .mockResolvedValueOnce({ messages: [{ id: '2', role: 'user', content: 'session a' }] })
    apiOverrides.listSessionHistory = history
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/history-a', probe)
    await waitFor(() => expect(history).toHaveBeenCalledTimes(1))
    await userEvent.click(screen.getByTestId('send-warmup'))
    await userEvent.click(screen.getByText('open b'))
    await screen.findByText('session b')
    expect(history.mock.calls[0][3].aborted).toBe(true)
    await act(async () => finish({ messages: [{ id: '3', role: 'user', content: 'stale' }] }))
    expect(probe.messages.map(m => m.content)).toEqual(['session b'])
    await userEvent.click(screen.getByText('open a'))
    await waitFor(() => expect(probe.messages.map(m => m.content)).toEqual(['session a', 'warmup']))
    expect(history).toHaveBeenCalledTimes(3)
  }, 15000)

  it('uses the checkpoint page when a restored submission receipt arrives before history', async () => {
    localStorage.setItem('agentnexus.pending.receipt', JSON.stringify({ id: 'p', text: 'q', delivery: 'sent', attachments: [] }))
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'receipt', restored: true })
    let finish!: (page: unknown) => void
    apiOverrides.listSessionHistory = vi.fn(() => new Promise(resolve => { finish = resolve }))
    apiOverrides.getSubmissionReceipt = vi.fn().mockResolvedValue({ recovery: {
      run_id: 'r', session_id: 'receipt', question: 'q', answer: 'saved', status: 'finished', persisted: true,
    } })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/receipt', probe)
    await waitFor(() => expect(apiOverrides.getSubmissionReceipt).toHaveBeenCalledWith('receipt', 'p'))
    await act(async () => finish({ messages: [
      { id: '1', role: 'user', content: 'q' }, { id: '2', role: 'assistant', content: 'saved' },
    ] }))
    expect(probe.messages.map(m => m.content)).toEqual(['q', 'saved'])
    expect(localStorage.getItem('agentnexus.pending.receipt')).toBeNull()
  }, 15000)

  it('leaves a live run alone when a prior cancellation did not match', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'unmatched', restored: true })
    apiOverrides.getSessionRecovery = vi.fn().mockResolvedValueOnce({ recovery: null }).mockResolvedValue({ recovery: {
      session_id: 'unmatched', run_id: 'previous', question: 'q', answer: 'stale', status: 'finished', persisted: true,
    } })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/unmatched', probe)
    await waitFor(() => expect(apiOverrides.getSessionRecovery).toHaveBeenCalledTimes(1))
    await act(async () => {
      lastWs()._receive({ type: 'run_started', run_id: 'current' })
      lastWs()._receive({ type: 'cancelled', status: 'not_running', matched: false })
    })
    expect(probe.isRunning).toBe(true)
    expect(apiOverrides.getSessionRecovery).toHaveBeenCalledTimes(1)
  }, 15000)

  it('uses only the matching resume completion, overrides the partial draft once and ignores stale recovery', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'resume', restored: true })
    let resolveStatus!: (status: unknown) => void
    const status = vi.fn().mockResolvedValueOnce({ recovery: null })
      .mockImplementationOnce(() => new Promise(resolve => { resolveStatus = resolve }))
    apiOverrides.getSessionRecovery = status
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/resume', probe)
    await waitFor(() => expect(status).toHaveBeenCalledTimes(1))
    await userEvent.click(screen.getByTestId('send-warmup'))
    const recovery = {
      run_id: 'active', session_id: 'resume', question: 'warmup', answer: 'complete',
      status: 'finished', persisted: true, execution_active: false, timeline_error: 'incomplete',
    }
    const done = { type: 'done', session_id: 'resume', run_id: 'active', recovery }
    await act(async () => {
      lastWs()._receive({ type: 'run_started', run_id: 'active' })
      lastWs()._receive({ type: 'token', run_id: 'active', seq: 1, content: 'partial' })
      lastWs().onopen?.(new Event('open'))
      lastWs()._receive({ ...done, recovery: { ...recovery, run_id: 'other' } })
      lastWs()._receive({ ...done, recovery: { ...recovery, session_id: 'other' } })
    })
    expect(probe.isRunning).toBe(true)
    expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'partial'])
    await act(async () => {
      lastWs()._receive({ type: 'token', run_id: 'active', seq: 2, content: ' buffered' })
      lastWs()._receive(done)
      lastWs()._receive(done)
      resolveStatus({ recovery: { ...recovery, answer: '', status: 'running', execution_active: true, persisted: false } })
    })
    expect(probe.isRunning).toBe(false)
    expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'complete'])
    expect(screen.getByText(/事件记录不完整/)).toBeInTheDocument()
    expect(JSON.parse(localStorage.getItem('agentnexus.recovery.resume')!)).toMatchObject(recovery)
  }, 15000)

  it('does not append a second assistant when terminal recovery precedes the replay tail', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'tail', restored: true })
    const recovery = {
      run_id: 'active', session_id: 'tail', question: 'warmup', answer: 'full answer',
      status: 'finished', persisted: true, execution_active: false,
    }
    const status = vi.fn().mockResolvedValueOnce({ recovery: null }).mockResolvedValueOnce({ recovery })
    apiOverrides.getSessionRecovery = status
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/tail', probe)
    await waitFor(() => expect(status).toHaveBeenCalledTimes(1))
    await userEvent.click(screen.getByTestId('send-warmup'))
    await act(async () => {
      lastWs()._receive({ type: 'run_started', run_id: 'active' })
      lastWs()._receive({ type: 'token', run_id: 'active', seq: 1, content: 'full' })
    })
    await act(async () => lastWs().onopen?.(new Event('open')))
    expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'full answer'])
    await act(async () => {
      lastWs()._receive({ type: 'token', run_id: 'active', seq: 2, content: ' answer' })
      lastWs()._receive({ type: 'done', session_id: 'tail', run_id: 'active', recovery })
    })
    expect(probe.messages.map(m => m.content)).toEqual(['warmup', 'full answer'])
  }, 15000)

  it('keeps checkpoint history authoritative when recovery finishes first', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'branch', restored: true })
    let resolvePage!: (page: unknown) => void
    apiOverrides.listSessionHistory = vi.fn().mockImplementation(() => new Promise(resolve => { resolvePage = resolve }))
    apiOverrides.getSessionRecovery = vi.fn().mockResolvedValue({ recovery: {
      run_id: 'later', session_id: 'branch', question: 'undone', answer: 'old branch',
      status: 'finished', persisted: true, execution_active: false, timeline_error: 'event write failed',
    } })
    const probe = { messages: [] as ProbeState['messages'], isRunning: false }
    await renderChat('/chat/branch', probe)
    await waitFor(() => expect(apiOverrides.getSessionRecovery).toHaveBeenCalled())
    await act(async () => resolvePage({ messages: [{ role: 'user', id: '1', content: 'visible branch' }] }))
    expect(probe.messages.map(m => m.content)).toEqual(['visible branch'])
    await screen.findByText(/事件记录不完整/)
  }, 15000)

  it('requests a bounded page and prepends older rows once without replacing live messages', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'history-test', restored: true })
    const message = (id: string, content: string) => ({ id, content, role: 'user' })
    const history = vi.fn().mockResolvedValueOnce({ messages: [message('3', 'latest')], has_more: true, before_id: '3' })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ messages: [message('1', 'oldest'), message('3', 'latest')], has_more: false })
    apiOverrides.listSessionHistory = history
    const probe = { messages: [] as ProbeState['messages'], isRunning: false }
    await renderChat('/chat/history-test', probe)
    await screen.findByText('latest')
    expect(history.mock.calls[0].slice(0, 2)).toEqual([50, 'history-test'])
    await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
    await screen.findByText(/加载会话历史失败/)
    expect(screen.getByText('latest')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '加载更早的消息' }))
    await screen.findByText('oldest')
    expect(history.mock.calls[2].slice(0, 3)).toEqual([50, 'history-test', '3'])
    expect(probe.messages.map(m => m.content)).toEqual(['oldest', 'latest'])
    expect(screen.queryByRole('button', { name: '加载更早的消息' })).toBeNull()
  }, 15000)
})

describe('ChatPage attachments', () => {
  it('shows a todo load failure and retries instead of presenting an empty list', async () => {
    vi.stubGlobal('innerWidth', 1440)
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'todo-recovery', restored: true })
    apiOverrides.getTodos = vi.fn().mockRejectedValue(new Error('offline'))
    await renderChat('/chat/todo-recovery', { messages: [], isRunning: false })
    await screen.findByText(/待办列表加载失败/)
    apiOverrides.getTodos = vi.fn().mockResolvedValue({ items: [{ id: 1, description: 'recovered task', status: 'pending' }] })
    await userEvent.click(screen.getByRole('button', { name: '重试待办列表' }))
    await screen.findByText('recovered task')
    expect(screen.queryByText(/待办列表加载失败/)).not.toBeInTheDocument()
  }, 15000)
  it('shows an unacknowledged send as pending and retains its original prompt', async () => {
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'pending-visible', restored: true })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/pending-visible', probe)
    await userEvent.type(messageInput(), 'retain pending prompt')
    await userEvent.click(screen.getByRole('button', { name: '发送消息' }))
    await screen.findByText('正在等待发送回执…')
    expect(screen.getByRole('button', { name: '查询发送状态' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '复制原请求' })).toBeInTheDocument()
    expect(probe.isRunning).toBe(false)
  })
  it('preserves the requested session and draft when restore fails and retries it explicitly', async () => {
    apiOverrides.restoreSession = vi.fn().mockRejectedValueOnce(new Error('backend offline')).mockResolvedValue({ session_id: 'restore-failure', restored: true })
    apiOverrides.createSession = vi.fn().mockResolvedValue({ session_id: 'unexpected-new' })
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/restore-failure', probe)
    await screen.findByText(/恢复会话失败/)
    await userEvent.type(messageInput(), 'keep this draft')
    await userEvent.click(screen.getByRole('button', { name: '重试恢复会话' }))
    await waitFor(() => expect(apiOverrides.restoreSession).toHaveBeenCalledTimes(2))
    expect(messageInput().value).toBe('keep this draft')
    expect(apiOverrides.createSession).not.toHaveBeenCalled()
    expect(MockWebSocket.instances.map(socket => socket.url)).toEqual(['ws://127.0.0.1:18765/api/ws/agent/restore-failure'])
  })

  it('ignores delayed attachment checks from another chat', async () => {
    let finish!: (stats: unknown[]) => void
    const file = { path: 'C:/docs/old.txt', name: 'old.txt', size: 10 }
    const statFiles = vi.fn(() => new Promise(resolve => { finish = resolve }))
    mockBridge({ statFiles, pickFiles: vi.fn().mockResolvedValue([file]) })
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/history-a', probe)
    await userEvent.click(await screen.findByRole('button', { name: '添加附件' }))
    await waitFor(() => expect(statFiles).toHaveBeenCalled())
    await userEvent.click(screen.getByText('open b'))
    await waitFor(() => expect(apiOverrides.restoreSession).toHaveBeenCalledWith('history-b'))
    await act(async () => finish([{ path: file.path, ok: false, size: 0 }]))
    expect(probe.messages.some(row => row.content.includes('old.txt'))).toBe(false)
  }, 15000)

  it('retains the draft if the bridge cannot verify every attachment', async () => {
    const file = { path: 'C:/docs/selected.txt', name: 'selected.txt', size: 10 }
    const statFiles = vi.fn().mockResolvedValueOnce([{ ...file, ok: true }]).mockResolvedValueOnce([]).mockRejectedValueOnce(new Error('offline'))
    mockBridge({ statFiles, pickFiles: vi.fn().mockResolvedValue([file, file]) })
    apiOverrides.restoreSession = vi.fn(async session_id => ({ session_id, restored: true }))
    await renderChat('/chat/files', { messages: [], isRunning: false })
    await userEvent.click(await screen.findByRole('button', { name: '添加附件' }))
    await waitFor(() => expect(screen.getAllByText(file.name)).toHaveLength(1))
    await userEvent.type(messageInput(), 'keep draft{Enter}')
    await screen.findByText(/请移除或重新选择后发送/)
    await userEvent.click(screen.getByRole('button', { name: '发送消息' }))
    await screen.findByText(/无法检查附件/)
    expect(messageInput().value).toBe('keep draft')
    expect(sentPayloads().filter(row => row.type === 'send_message')).toHaveLength(0)
  }, 15000)

  it('keeps edits made while attachment validation is pending', async () => {
    mockBridge()
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 'validation-draft', restored: true })
    const file = { path: 'C:\\docs\\pending.txt', name: 'pending.txt', size: 12 }
    const stat = { path: file.path, ok: true, size: 12 }
    const statFiles = vi.fn().mockResolvedValue([stat])
    window.electronAPI!.statFiles = statFiles
    window.electronAPI!.pickFiles = vi.fn().mockResolvedValue([file])
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/validation-draft', probe)
    await userEvent.click(await screen.findByRole('button', { name: '添加附件' }))
    await screen.findByText(file.name)
    const input = messageInput()
    await userEvent.clear(input)
    await userEvent.type(input, 'initial request')
    let release: (stats: typeof stat[]) => void = () => { throw new Error('Validation has not started') }
    const validation = new Promise<typeof stat[]>(resolve => { release = resolve })
    statFiles.mockReturnValueOnce(validation)
    await userEvent.click(screen.getByRole('button', { name: '发送消息' }))
    await userEvent.type(input, ' with more details')
    await act(async () => { release([stat]); await validation })
    await waitFor(() => expect(input.value).toBe('initial request with more details'))
    expect(sentPayloads().filter(payload => payload.type === 'send_message')).toHaveLength(0)
    expect(screen.getByText(file.name)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '发送消息' }))
    await waitFor(() => expect(sentPayloads().filter(payload => payload.type === 'send_message')).toEqual([
      expect.objectContaining({ content: 'initial request with more details', attachments: [
        { ...file, mime: 'application/octet-stream' },
      ] }),
    ]))
  })

  it('blocks send when an attached file was deleted, then recovers', async () => {
    mockBridge()
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 's1', restored: true })
    const statFiles = window.electronAPI!.statFiles as any
    statFiles.mockResolvedValue([{ path: 'C:\\docs\\a.txt', ok: true, size: 12 }])
    ;(window.electronAPI!.pickFiles as any).mockResolvedValue([{ path: 'C:\\docs\\a.txt', name: 'a.txt', size: 12 }])

    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/s1', probe)

    await userEvent.click(await screen.findByTitle('添加附件（本地文件，按路径引用）'))
    await waitFor(() => expect(screen.getByText('a.txt')).toBeInTheDocument())

    const ta = messageInput()
    await userEvent.type(ta, 'hello agent')

    statFiles.mockResolvedValue([{ path: 'C:\\docs\\a.txt', ok: false, size: 0 }])
    await userEvent.type(ta, '{Enter}')
    await waitFor(() =>
      expect(probe.messages.some(m => m.content.includes('附件已失效'))).toBe(true),
    )
    expect(ta.value).toBe('hello agent')
    const chip = screen.getByTitle('C:\\docs\\a.txt') as HTMLElement
    expect(chip.style.textDecoration).toBe('line-through')
    expect(sentPayloads().filter(p => p.type === 'send_message')).toHaveLength(0)

    statFiles.mockResolvedValue([{ path: 'C:\\docs\\a.txt', ok: true, size: 12 }])
    await userEvent.click(screen.getByTitle('移除附件'))
    await userEvent.click(screen.getByTitle('添加附件（本地文件，按路径引用）'))
    await waitFor(() => expect(screen.getByText('a.txt')).toBeInTheDocument())
    await userEvent.type(ta, '{Enter}')

    await waitFor(() => {
      const sends = sentPayloads().filter(p => p.type === 'send_message' && p.content === 'hello agent')
      expect(sends).toHaveLength(1)
      expect(sends[0].attachments).toEqual([
        { path: 'C:\\docs\\a.txt', name: 'a.txt', size: 12, mime: 'application/octet-stream' },
      ])
    })
    await waitFor(() => {
      const chips = screen.getAllByTitle('C:\\docs\\a.txt')
      expect(chips.length).toBe(1)
    })
  })

  it('carries attachments through lazy session creation on first send', async () => {
    const workspace = 'C:/project'
    mockBridge({ getProjects: vi.fn().mockResolvedValue({ projects: [workspace], lastProject: workspace }) })
    apiOverrides.createSession = vi.fn().mockResolvedValue({ session_id: 's-new', workspace })
    const statFiles = window.electronAPI!.statFiles as any
    statFiles.mockResolvedValue([{ path: 'C:\\pics\\c.png', ok: true, size: 7 }])
    ;(window.electronAPI!.pickFiles as any).mockResolvedValue([{ path: 'C:\\pics\\c.png', name: 'c.png', size: 7 }])

    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/', probe)

    await userEvent.click(await screen.findByTitle('添加附件（本地文件，按路径引用）'))
    await waitFor(() => expect(screen.getByText('c.png')).toBeInTheDocument())
    const ta = messageInput()
    await userEvent.type(ta, 'first q{Enter}')

    await waitFor(() => expect(apiOverrides.createSession).toHaveBeenCalledWith(undefined, workspace, false))
    await waitFor(() => {
      const sends = sentPayloads().filter(p => p.type === 'send_message' && p.content === 'first q')
      expect(sends).toHaveLength(1)
      expect(sends[0].attachments).toEqual([
        { path: 'C:\\pics\\c.png', name: 'c.png', size: 7, mime: 'image/png' },
      ])
    })
  })

  it('hides the paperclip without the Electron bridge', async () => {
    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/', probe)
    await screen.findByRole('textbox', { name: '消息输入' })
    expect(screen.queryByTitle('添加附件（本地文件，按路径引用）')).not.toBeInTheDocument()
  })

  it('queues attachment sends while running and drains them with attachments', async () => {
    mockBridge()
    apiOverrides.restoreSession = vi.fn().mockResolvedValue({ session_id: 's1', restored: true })
    const statFiles = window.electronAPI!.statFiles as any
    statFiles.mockResolvedValue([{ path: 'C:\\b.png', ok: true, size: 5 }])
    ;(window.electronAPI!.pickFiles as any).mockResolvedValue([{ path: 'C:\\b.png', name: 'b.png', size: 5 }])

    const probe: ProbeState = { messages: [], isRunning: false }
    await renderChat('/chat/s1', probe)
    await screen.findByRole('textbox', { name: '消息输入' })

    await userEvent.click(screen.getByTestId('send-warmup'))
    await act(async () => { lastWs()._receive({ type: 'run_started', run_id: 'warmup-run', seq: 0 }) })
    await waitFor(() => expect(probe.isRunning).toBe(true))

    await userEvent.click(await screen.findByTitle('添加附件（本地文件，按路径引用）'))
    await waitFor(() => expect(screen.getByText('b.png')).toBeInTheDocument())
    const ta = messageInput()
    await userEvent.type(ta, 'queued q{Enter}')

    await sleep(150)
    expect(sentPayloads().filter(p => p.type === 'send_message' && p.content === 'queued q')).toHaveLength(0)

    await act(async () => { lastWs()._receive({ type: 'done' }) })
    await waitFor(() => {
      const sends = sentPayloads().filter(p => p.type === 'send_message' && p.content === 'queued q')
      expect(sends).toHaveLength(1)
      expect(sends[0].attachments).toEqual([
        { path: 'C:\\b.png', name: 'b.png', size: 5, mime: 'image/png' },
      ])
    })
  })
})
