import type { AttachmentRef } from './api'

type EventHandler = (data: any) => void


class SessionConnection {
  ws: WebSocket | null = null
  reconnectTimer: ReturnType<typeof setTimeout> | null = null
  lastCursor: number = 0
  lastEventSeq: number = 0
  runId: string | null = null
}


class WebSocketPool {
  private connections = new Map<string, SessionConnection>()
  private handlers = new Map<string, Map<string, Set<EventHandler>>>()
  private baseUrl = 'ws://127.0.0.1:18765'

  connect(sessionId: string, options?: { resumeFrom?: number }): void {
    const existing = this.connections.get(sessionId)
    if (existing?.ws?.readyState === WebSocket.OPEN) return

    const prevEventSeq = existing?.lastEventSeq ?? 0

    if (existing) {
      this.cleanupConnection(existing)
    }

    const conn = new SessionConnection()
    conn.lastEventSeq = prevEventSeq
    conn.lastCursor = existing?.lastCursor ?? 0
    conn.runId = existing?.runId ?? null
    this.connections.set(sessionId, conn)

    let path = `/api/ws/agent/${sessionId}`
    const params: string[] = []
    if (options?.resumeFrom != null && options.resumeFrom > 0) {
      params.push(`resumeFrom=${options.resumeFrom}`)
    }
    if (conn.runId) {
      params.push(`resumeRunId=${encodeURIComponent(conn.runId)}`)
      params.push(`resumeEventsFrom=${prevEventSeq}`)
    }
    if (params.length > 0) {
      path += `?${params.join('&')}`
    }
    const url = window.electronAPI?.transport?.socketURL(path) ?? `${this.baseUrl}${path}`
    conn.ws = new WebSocket(url)

    conn.ws.onopen = () => {
      this.emit(sessionId, 'connected', {})
    }

    conn.ws.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data)
        if (data.type === 'subagent_event' && !data.seq) {
          this.emit(sessionId, data.type, data)
          return
        }
        if ((data.type === 'run_started' || data.type === 'message_ack') && typeof data.run_id === 'string') {
          if (conn.runId !== data.run_id) {
            conn.lastEventSeq = 0
            conn.lastCursor = 0
            conn.runId = data.run_id
          }
        } else if (data.run_id && conn.runId && data.run_id !== conn.runId) {
          return
        }
        if (typeof data.seq === 'number' && data.seq > 0) {
          if (data.run_id === conn.runId && data.seq <= conn.lastEventSeq) return
          conn.lastEventSeq = data.seq
        }
        this.emit(sessionId, data.type, data)
      } catch (e) {
        console.error('WS parse error:', e)
      }
    }

    conn.ws.onclose = () => {
      this.emit(sessionId, 'disconnected', {})
      this.scheduleReconnect(sessionId)
    }

    conn.ws.onerror = () => {
      this.emit(sessionId, 'connection_error', { message: '连接失败，正在尝试重新连接' })
    }
  }

  disconnect(sessionId: string): void {
    const conn = this.connections.get(sessionId)
    if (conn) {
      this.cleanupConnection(conn)
      this.connections.delete(sessionId)
    }
    this.handlers.delete(sessionId)
  }

  disconnectAll(): void {
    for (const conn of this.connections.values()) {
      this.cleanupConnection(conn)
    }
    this.connections.clear()
    this.handlers.clear()
  }

  send(sessionId: string, data: any): boolean {
    const conn = this.connections.get(sessionId)
    if (conn?.ws?.readyState === WebSocket.OPEN) {
      try { conn.ws.send(JSON.stringify(data)); return true } catch { return false }
    }
    return false
  }

  sendMessage(sessionId: string, content: string, attachments?: AttachmentRef[], clientMessageId: string = crypto.randomUUID()): boolean {
    return this.send(sessionId, { type: 'send_message', content, attachments: attachments?.length ? attachments : undefined, client_message_id: clientMessageId })
  }

  cancel(sessionId: string, runId: string | null, clientMessageId?: string): boolean {
    return this.send(sessionId, { type: 'cancel', run_id: runId, client_message_id: clientMessageId })
  }

  cancelSubagent(sessionId: string, subagentId: string): boolean {
    return this.send(sessionId, { type: 'cancel_subagent', subagent_id: subagentId })
  }

  confirm(sessionId: string, runId: string, approved: boolean, confirmationId?: string): boolean {
    return this.send(sessionId, { type: 'confirm', run_id: runId, approved, confirmation_id: confirmationId })
  }

  on(sessionId: string, event: string, handler: EventHandler): () => void {
    if (!this.handlers.has(sessionId)) this.handlers.set(sessionId, new Map())
    const byEvent = this.handlers.get(sessionId)!
    if (!byEvent.has(event)) byEvent.set(event, new Set())
    byEvent.get(event)!.add(handler)
    return () => this.off(sessionId, event, handler)
  }

  off(sessionId: string, event: string, handler: EventHandler): void {
    this.handlers.get(sessionId)?.get(event)?.delete(handler)
  }

  isConnected(sessionId: string): boolean {
    return this.connections.get(sessionId)?.ws?.readyState === WebSocket.OPEN
  }

  hasConnection(sessionId: string): boolean {
    return this.connections.has(sessionId)
  }

  getConnection(sessionId: string): SessionConnection | undefined {
    return this.connections.get(sessionId)
  }

  private emit(sessionId: string, event: string, data: any): void {
    const byEvent = this.handlers.get(sessionId)
    byEvent?.get(event)?.forEach(h => h(data))
    byEvent?.get('*')?.forEach(h => h(data))
  }

  private cleanupConnection(conn: SessionConnection): void {
    if (conn.reconnectTimer) {
      clearTimeout(conn.reconnectTimer)
      conn.reconnectTimer = null
    }
    if (conn.ws) {
      conn.ws.onclose = null
      conn.ws.onerror = null
      conn.ws.onmessage = null
      conn.ws.onopen = null
      conn.ws.close()
      conn.ws = null
    }
  }

  private scheduleReconnect(sessionId: string): void {
    const conn = this.connections.get(sessionId)
    if (!conn) return
    conn.reconnectTimer = setTimeout(() => {
      if (this.connections.has(sessionId)) {
        this.connect(sessionId, { resumeFrom: conn.lastCursor })
      }
    }, 3000)
  }
}


export const wsPool = new WebSocketPool()


class AgentWebSocketCompat {
  private _activeSessionId: string | null = null
  private _pendingHandlers = new Map<string, Set<EventHandler>>()

  get sessionId() { return this._activeSessionId }

  connect(sessionId: string, _apiKey?: string) {
    this._activeSessionId = sessionId
    wsPool.connect(sessionId)
    for (const [event, handlers] of this._pendingHandlers) {
      for (const handler of handlers) {
        wsPool.on(sessionId, event, handler)
      }
    }
    this._pendingHandlers.clear()
  }

  disconnect() {
    if (this._activeSessionId) {
      wsPool.disconnect(this._activeSessionId)
      this._activeSessionId = null
    }
  }

  send(data: any) {
    if (this._activeSessionId) wsPool.send(this._activeSessionId, data)
  }

  sendMessage(content: string, attachments?: AttachmentRef[]) {
    if (this._activeSessionId) wsPool.sendMessage(this._activeSessionId, content, attachments)
  }

  cancel(runId: string) {
    if (this._activeSessionId) wsPool.cancel(this._activeSessionId, runId)
  }

  confirm(runId: string, approved: boolean) {
    if (this._activeSessionId) wsPool.confirm(this._activeSessionId, runId, approved)
  }

  on(event: string, handler: EventHandler) {
    if (this._activeSessionId) return wsPool.on(this._activeSessionId, event, handler)
    if (!this._pendingHandlers.has(event)) this._pendingHandlers.set(event, new Set())
    this._pendingHandlers.get(event)!.add(handler)
    return () => {
      this._pendingHandlers.get(event)?.delete(handler)
      wsPool.off(this._activeSessionId!, event, handler)
    }
  }

  off(event: string, handler: EventHandler) {
    this._pendingHandlers.get(event)?.delete(handler)
    if (this._activeSessionId) wsPool.off(this._activeSessionId, event, handler)
  }
}

export const agentWs = new AgentWebSocketCompat()
