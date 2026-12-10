import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

class MockWebSocket {
  static OPEN = 1
  static CONNECTING = 0
  static CLOSED = 3

  readyState = MockWebSocket.OPEN
  onopen: ((ev: Event) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  send = vi.fn()
  close = vi.fn()

  constructor(public url: string) {
    setTimeout(() => this.onopen?.(new Event('open')), 0)
  }

  _receive(data: any) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(data) }))
  }

  _close() {
    this.onclose?.(new CloseEvent('close'))
  }

  _error() {
    this.onerror?.(new Event('error'))
  }
}

describe('AgentWebSocket', () => {
  let agentWs: typeof import('../services/ws').agentWs
  let wsPool: typeof import('../services/ws').wsPool

  beforeEach(async () => {
    vi.useFakeTimers()
    global.WebSocket = MockWebSocket as any

    vi.resetModules()
    const mod = await import('../services/ws')
    agentWs = mod.agentWs
    wsPool = mod.wsPool
  })

  afterEach(() => {
    agentWs.disconnect()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  function getWs(sessionId: string): MockWebSocket {
    const conn = (wsPool as any).connections.get(sessionId)
    return conn?.ws
  }

  describe('connect', () => {
    it('creates WebSocket with correct URL', () => {
      agentWs.connect('session-123')

      const ws = getWs('session-123')
      expect(ws.url).toBe('ws://127.0.0.1:18765/api/ws/agent/session-123')
    })

    it('emits connected event on open', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      agentWs.on('connected', handler)

      vi.runAllTimers()

      expect(handler).toHaveBeenCalledWith({})
    })

    it('routes background child updates independently from the current chat turn', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')
      const onChild = vi.fn()
      const onToken = vi.fn()
      agentWs.on('subagent_event', onChild)
      agentWs.on('token', onToken)
      ws._receive({ type: 'run_started', run_id: 'new-run', seq: 0 })
      const background = { type: 'subagent_event', kind: 'communication', run_id: 'previous-run', subagent_id: 'reader' }
      ws._receive(background)
      ws._receive({ type: 'token', run_id: 'previous-run', seq: 1, content: 'stale' })
      ws._receive({ type: 'token', run_id: 'new-run', seq: 1, content: 'current' })
      expect(onChild).toHaveBeenCalledExactlyOnceWith(background)
      expect(onToken).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ content: 'current' }))
    })
  })

  describe('disconnect', () => {
    it('closes the WebSocket and clears sessionId', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.disconnect()

      expect(ws.close).toHaveBeenCalled()
      expect(agentWs.sessionId).toBeNull()
    })

    it('clears reconnect timer when one exists', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')
      ws._close()

      const conn = (wsPool as any).connections.get('session-123')
      expect(conn.reconnectTimer).not.toBeNull()

      agentWs.disconnect()

      expect(agentWs.sessionId).toBeNull()
    })
  })

  describe('send', () => {
    it('sends JSON data when connected', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.send({ type: 'test', data: 'hello' })

      expect(ws.send).toHaveBeenCalledWith(JSON.stringify({ type: 'test', data: 'hello' }))
    })

    it('does not throw when sessionId is null', () => {
      expect(() => agentWs.send({ type: 'test' })).not.toThrow()
    })

    it('does not send when readyState is not OPEN', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')
      ws.readyState = MockWebSocket.CLOSED

      agentWs.send({ type: 'test' })

      expect(ws.send).not.toHaveBeenCalled()
    })
  })

  describe('sendMessage', () => {
    it('sends send_message type', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.sendMessage('hello world')

      expect(JSON.parse(ws.send.mock.calls.at(-1)?.[0] ?? '{}')).toEqual({ type: 'send_message', content: 'hello world', client_message_id: expect.any(String) })
    })

    it('includes attachments when non-empty', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')
      const attachments = [{ path: 'C:\\a.png', name: 'a.png', size: 10, mime: 'image/png' }]

      agentWs.sendMessage('see this', attachments)

      expect(JSON.parse(ws.send.mock.calls.at(-1)?.[0] ?? '{}')).toEqual({ type: 'send_message', content: 'see this', attachments, client_message_id: expect.any(String) })
    })

    it('omits empty attachments and includes a submission id', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.sendMessage('hello world', [])

      expect(JSON.parse(ws.send.mock.calls.at(-1)?.[0] ?? '{}')).toEqual({ type: 'send_message', content: 'hello world', client_message_id: expect.any(String) })
    })
  })

  describe('cancel', () => {
    it('sends cancel type with run_id', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.cancel('run-456')

      expect(ws.send).toHaveBeenCalledWith(
        JSON.stringify({ type: 'cancel', run_id: 'run-456' })
      )
    })
  })

  describe('confirm', () => {
    it('sends confirm type with run_id and approved', () => {
      agentWs.connect('session-123')
      const ws = getWs('session-123')

      agentWs.confirm('run-789', true)

      expect(ws.send).toHaveBeenCalledWith(
        JSON.stringify({ type: 'confirm', run_id: 'run-789', approved: true })
      )
    })
  })

  describe('event handling', () => {
    it('calls handler for specific event type', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      agentWs.on('answer', handler)

      const ws = getWs('session-123')
      ws._receive({ type: 'answer', content: 'hi' })

      expect(handler).toHaveBeenCalledWith({ type: 'answer', content: 'hi' })
    })

    it('calls wildcard handler for all events', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      agentWs.on('*', handler)

      const ws = getWs('session-123')
      ws._receive({ type: 'answer', content: 'hi' })

      expect(handler).toHaveBeenCalledWith({ type: 'answer', content: 'hi' })
    })

    it('off removes handler', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      agentWs.on('answer', handler)
      agentWs.off('answer', handler)

      const ws = getWs('session-123')
      ws._receive({ type: 'answer', content: 'hi' })

      expect(handler).not.toHaveBeenCalled()
    })

    it('on returns unsubscribe function', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      const unsub = agentWs.on('answer', handler)

      unsub()

      const ws = getWs('session-123')
      ws._receive({ type: 'answer', content: 'hi' })

      expect(handler).not.toHaveBeenCalled()
    })

    it('handles invalid JSON gracefully', () => {
      const consoleSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      agentWs.connect('session-123')

      const ws = getWs('session-123')
      ws.onmessage?.(new MessageEvent('message', { data: 'not json' }))

      expect(consoleSpy).toHaveBeenCalledWith('WS parse error:', expect.any(Error))
      consoleSpy.mockRestore()
    })
  })

  describe('reconnect', () => {
    it('emits disconnected and schedules reconnect on close', () => {
      const disconnectHandler = vi.fn()

      agentWs.connect('session-123')
      agentWs.on('disconnected', disconnectHandler)

      const ws = getWs('session-123')
      ws._close()

      expect(disconnectHandler).toHaveBeenCalled()
    })

    it('does not reconnect when sessionId is null', () => {
      agentWs.connect('session-123')
      agentWs.disconnect()

      expect(agentWs.sessionId).toBeNull()
    })

    it('keeps handlers across reconnect (bug4: pool-level handlers)', () => {
      const handler = vi.fn()
      agentWs.connect('session-123')
      agentWs.on('thinking', handler)

      const ws1 = getWs('session-123')
      ws1.readyState = MockWebSocket.CLOSED
      ws1._close()
      vi.runAllTimers()

      const ws2 = getWs('session-123')
      expect(ws2).not.toBe(ws1)
      ws2._receive({ type: 'thinking', content: 'hi' })

      expect(handler).toHaveBeenCalledWith({ type: 'thinking', content: 'hi' })
    })
  })

  describe('error event', () => {
    it('emits a connection error independently of task failures', () => {
      const errorHandler = vi.fn()

      agentWs.connect('session-123')
      agentWs.on('connection_error', errorHandler)

      const ws = getWs('session-123')
      ws._error()

      expect(errorHandler).toHaveBeenCalledWith({ message: '连接失败，正在尝试重新连接' })
    })
  })
})
