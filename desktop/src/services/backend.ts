export type BackendStatus = 'offline' | 'degraded' | 'ready'

async function fetchStatus(url: string): Promise<{ ok: boolean; body: unknown } | null> {
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(2000) })
    const body: unknown = await response.json().catch(() => null)
    return { ok: response.ok, body }
  } catch {
    return null
  }
}

function readStatus(body: unknown): string {
  if (typeof body !== 'object' || body === null) return ''
  const status = (body as { status?: unknown }).status
  return typeof status === 'string' ? status : ''
}

export async function probeBackend(port: number): Promise<BackendStatus> {
  const alive = await fetchStatus(`http://127.0.0.1:${port}/alive`)
  if (!alive || !alive.ok) return 'offline'
  const health = await fetchStatus(`http://127.0.0.1:${port}/health`)
  if (!health) return 'offline'
  const status = readStatus(health.body)
  if (!status) return 'degraded'
  return status === 'ok' ? 'ready' : 'degraded'
}