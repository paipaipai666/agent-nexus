export type BackendStatus = 'offline' | 'degraded' | 'ready'

interface ProbeResult {
  ok: boolean
  body: unknown
}

async function fetchStatus(url: string): Promise<ProbeResult | null> {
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

function fromHealth(health: ProbeResult | null): BackendStatus | null {
  const status = readStatus(health?.body)
  if (status === 'ok') return 'ready'
  if (status === 'degraded') return 'degraded'
  return null
}

export async function probeBackend(port: number): Promise<BackendStatus> {
  const base = window.electronAPI?.transport?.httpBase ?? `http://127.0.0.1:${port}`
  const [alive, health] = await Promise.all([fetchStatus(`${base}/alive`), fetchStatus(`${base}/health`)])
  if (alive?.ok) return fromHealth(health) ?? 'degraded'
  return fromHealth(health) ?? 'offline'
}