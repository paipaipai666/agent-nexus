import { describe, it, expect, vi, beforeEach } from 'vitest'
import { api } from '../services/api'

const mockFetch = vi.fn()
global.fetch = mockFetch

function mockJsonResponse(data: unknown, ok = true, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(data), { status: ok ? status : status === 200 ? 500 : status }))
}

describe('api service', () => {
  beforeEach(() => {
    mockFetch.mockReset()
  })

  it('encodes the active session and tool in audit requests', async () => {
    mockFetch.mockReturnValue(mockJsonResponse({ session_id: 's+1', entries: [], count: 0 }))
    const controller = new AbortController()
    await api.getAudit('s+1', 20, 'mcp&tool=other', controller.signal)
    const [url, init] = mockFetch.mock.calls[0]
    const query = new URL(url).searchParams
    expect(query.get('session_id')).toBe('s+1')
    expect(query.getAll('tool')).toEqual(['mcp&tool=other'])
    expect(query.get('limit')).toBe('20')
    controller.abort()
    expect(init.signal.aborted).toBe(true)
  })

  it('rejects checkpoint responses owned by a different session', async () => {
    const foreign = { id: 'old', session_id: 'other' }
    mockFetch.mockReturnValueOnce(mockJsonResponse({ session_id: 'other', head: null }))
      .mockReturnValueOnce(mockJsonResponse({ session_id: 'current', head: foreign }))
      .mockReturnValueOnce(mockJsonResponse({ checkpoints: [foreign] }))
      .mockReturnValueOnce(mockJsonResponse({ checkpoint: foreign }))
    await expect(api.getVersionStatus('current')).rejects.toThrow(/会话/)
    await expect(api.getVersionStatus('current')).rejects.toThrow(/会话/)
    await expect(api.getVersionLog('current')).rejects.toThrow(/会话/)
    await expect(api.versionUndo('current')).rejects.toThrow(/会话/)
  })

  it('encodes session and checkpoint ids for changes to version history', async () => {
    const session_id = 'c+1&x=other'
    const checkpoint = { id: 'id&cp_id=other', session_id }
    mockFetch.mockImplementation(() => mockJsonResponse({ checkpoint }))
    await api.versionUndo(session_id)
    await api.versionRedo(session_id)
    await api.versionJump(session_id, checkpoint.id)
    await api.versionReset(session_id)
    for (const [url, options] of mockFetch.mock.calls) {
      const query = new URL(url).searchParams
      expect(query.getAll('session_id')).toEqual([session_id])
      expect(options.method).toBe('POST')
      if (url.includes('/jump')) expect(query.getAll('cp_id')).toEqual([checkpoint.id])
    }
  })

  describe('createSession', () => {
    it('sends POST to /api/session', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ session_id: 'abc' }))

      const result = await api.createSession()

      expect(result.session_id).toBe('abc')
      const [url, options] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/session')
      expect(options.method).toBe('POST')
    })

    it('passes skill parameter', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ session_id: 'abc' }))

      await api.createSession('coding')

      const [, options] = mockFetch.mock.calls[0]
      const body = JSON.parse(options.body)
      expect(body.skill).toBe('coding')
    })
  })

  describe('getSessions', () => {
    it('sends GET to /api/sessions', async () => {
      const sessions = [{ session_id: 's1', skill: null }]
      mockFetch.mockReturnValue(mockJsonResponse({ sessions }))

      const result = await api.getSessions()

      expect(result.sessions).toHaveLength(1)
      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/sessions')
    })
  })

  describe('getTodos', () => {
    it('sends GET to session todos endpoint', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ items: [], count: 0 }))

      await api.getTodos('s1')

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/session/s1/todos')
    })
  })



  describe('listSkills', () => {
    it('sends GET to /api/skills', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ skills: [], count: 0 }))

      await api.listSkills()

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/skills')
    })
  })

  describe('listMemories', () => {
    it('sends GET with limit parameter', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ memories: [], count: 0 }))

      await api.listMemories(10)

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/memory/long?limit=10')
    })

    it('defaults limit to 20', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ memories: [], count: 0 }))

      await api.listMemories()

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('limit=20')
    })
  })

  describe('listShortMemories', () => {
    it('sends GET to /api/memory/short', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ messages: [], count: 0 }))

      await api.listShortMemories()

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/memory/short')
    })
  })

  describe('getConfig / updateConfig', () => {
    it('gets config via GET', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ llm_model_id: 'gpt-4' }))

      const result = await api.getConfig()

      expect(result.llm_model_id).toBe('gpt-4')
    })

    it('updates config via PUT', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ status: 'ok' }))

      await api.updateConfig('llm_model_id', 'gpt-4')

      const [url, options] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/config')
      expect(options.method).toBe('PUT')
      const body = JSON.parse(options.body)
      expect(body.key).toBe('llm_model_id')
      expect(body.value).toBe('gpt-4')
    })
  })

  describe('getStats / getLogs', () => {
    it('gets stats with days parameter', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ total_calls: 10 }))

      await api.getStats(14)

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/stats?days=14')
    })

    it('gets logs with days parameter', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({ traces: [] }))

      await api.getLogs(3)

      const [url] = mockFetch.mock.calls[0]
      expect(url).toContain('/api/logs?days=3')
    })
  })

  describe('error handling', () => {
    it('throws error with detail from response body', async () => {
      mockFetch.mockReturnValue(
        mockJsonResponse({ detail: 'Bad request' }, false, 400)
      )

      await expect(api.createSession()).rejects.toThrow('Bad request')
    })

    it('throws error with error.message when detail is missing', async () => {
      mockFetch.mockReturnValue(
        mockJsonResponse({ error: { message: 'Internal error' } }, false, 500)
      )

      await expect(api.getConfig()).rejects.toThrow('Internal error')
    })

    it('reports HTTP status when the server returns an unreadable body', async () => {
      mockFetch.mockReturnValue(
        Promise.resolve(new Response('invalid json', { status: 502 }))
      )

      await expect(api.getConfig()).rejects.toThrow('HTTP 502')
    })

    it('falls back to HTTP status code when no detail available', async () => {
      mockFetch.mockReturnValue(
        mockJsonResponse({}, false, 404)
      )

      await expect(api.getConfig()).rejects.toThrow('HTTP 404')
    })
  })

  describe('request headers', () => {
    it('sets Content-Type to application/json', async () => {
      mockFetch.mockReturnValue(mockJsonResponse({}))

      await api.getConfig()

      const [, options] = mockFetch.mock.calls[0]
      expect(new Headers(options.headers).get('Content-Type')).toBe('application/json')
    })
  })
})
