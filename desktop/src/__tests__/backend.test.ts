import { afterEach, describe, expect, it, vi } from 'vitest'
import { probeBackend } from '../services/backend'

const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const missing = () => json(404, { detail: 'Not Found' })

function stubFetch(alive: () => Response | Promise<Response>, health?: () => Response | Promise<Response>) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.endsWith('/alive')) return alive()
    if (url.endsWith('/health') && health) return health()
    throw new Error(`unexpected request ${url}`)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => { vi.unstubAllGlobals() })

describe('probeBackend', () => {
  it('reports ready when liveness and health both pass', async () => {
    stubFetch(() => ok({ status: 'alive' }), () => ok({ status: 'ok', checks: { llm: { status: 'ok' } } }))
    expect(await probeBackend(18765)).toBe('ready')
  })

  it('reports degraded for a 503 health body instead of offline', async () => {
    stubFetch(
      () => ok({ status: 'alive' }),
      () => json(503, { status: 'degraded', checks: { llm: { status: 'degraded', detail: 'API key not configured' } } }),
    )
    expect(await probeBackend(18765)).toBe('degraded')
  })

  it('reports degraded when health answers with a non-ok status', async () => {
    stubFetch(() => ok({ status: 'alive' }), () => ok({ status: 'degraded', checks: { mcp: { status: 'degraded' } } }))
    expect(await probeBackend(18765)).toBe('degraded')
  })

  it('reports degraded when the health body is unreadable', async () => {
    stubFetch(() => ok({ status: 'alive' }), () => new Response('not json', { status: 200 }))
    expect(await probeBackend(18765)).toBe('degraded')
  })

  it('reports degraded when liveness answers but readiness times out', async () => {
    stubFetch(() => ok({ status: 'alive' }), () => { throw new DOMException('timeout', 'TimeoutError') })
    expect(await probeBackend(18765)).toBe('degraded')
  })

  it('reports ready for a backend that predates the liveness route', async () => {
    stubFetch(missing, () => ok({ status: 'ok', checks: {} }))
    expect(await probeBackend(18765)).toBe('ready')
  })

  it('reports degraded for a backend that predates the liveness route and is unhealthy', async () => {
    stubFetch(missing, () => json(503, { status: 'degraded', checks: { llm: { status: 'degraded' } } }))
    expect(await probeBackend(18765)).toBe('degraded')
  })

  it('reports offline when the port serves something that is not AgentNexus', async () => {
    stubFetch(missing, missing)
    expect(await probeBackend(18765)).toBe('offline')
  })

  it('reports offline when liveness answers without a 200', async () => {
    stubFetch(() => json(503, { detail: 'unavailable' }), () => ok({ status: 'starting' }))
    expect(await probeBackend(18765)).toBe('offline')
  })

  it('reports offline when the backend cannot be reached', async () => {
    stubFetch(() => { throw new TypeError('fetch failed') }, () => { throw new TypeError('fetch failed') })
    expect(await probeBackend(18765)).toBe('offline')
  })
})