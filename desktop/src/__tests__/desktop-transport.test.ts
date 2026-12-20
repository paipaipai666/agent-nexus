import { afterEach, expect, it, vi } from 'vitest'
import { api } from '../services/api'
import { probeBackend } from '../services/backend'
import { wsPool } from '../services/ws'

afterEach(() => {
  wsPool.disconnect('preview')
  vi.unstubAllGlobals()
})

it('routes health and API requests through the shell and preserves websocket resume parameters', async () => {
  const requests = vi.fn<typeof fetch>().mockImplementation(async () => Response.json({ status: 'ok' }))
  vi.stubGlobal('fetch', requests)
  const sockets: string[] = []
  vi.stubGlobal('WebSocket', class {
    static OPEN = 1
    constructor(url: string) { sockets.push(url) }
    close() {}
  })
  vi.stubGlobal('electronAPI', {
    transport: { httpBase: '', socketURL: (path: string) => `ws://127.0.0.1:49123${path}&api_key=example` },
  })
  await probeBackend(49123)
  await api.getSessions()
  expect(requests.mock.calls.map(([url]) => url)).toEqual(['/alive', '/health', '/api/sessions'])
  wsPool.connect('preview', { resumeFrom: 9 })
  expect(sockets).toEqual(['ws://127.0.0.1:49123/api/ws/agent/preview?resumeFrom=9&api_key=example'])
})
