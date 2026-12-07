const args = process.argv.slice(2)
const portIndex = args.indexOf('--port')
const port = portIndex >= 0 ? Number(args[portIndex + 1]) : 18799
const base = `http://127.0.0.1:${port}`

async function probe(path) {
  try {
    const response = await fetch(`${base}${path}`, { signal: AbortSignal.timeout(2000) })
    return { status: response.status, body: await response.text() }
  } catch {
    return { status: 0, body: '' }
  }
}

const deadline = Date.now() + 120_000
let alive = { status: 0, body: '' }
while (Date.now() < deadline) {
  alive = await probe('/alive')
  if (alive.status !== 0) break
  await new Promise(resolve => setTimeout(resolve, 500))
}
if (alive.status !== 200) {
  console.error(`liveness probe failed: GET /alive returned ${alive.status} (expected 200)`)
  process.exit(1)
}
const health = await probe('/health')
if (health.status !== 503) {
  console.error(`readiness probe failed: GET /health returned ${health.status} without a provider (expected 503): ${health.body.slice(0, 200)}`)
  process.exit(1)
}
let status
try { status = JSON.parse(health.body).status } catch { status = undefined }
if (status !== 'degraded') {
  console.error(`readiness probe failed: GET /health status ${JSON.stringify(status)} without a provider (expected 'degraded'): ${health.body.slice(0, 200)}`)
  process.exit(1)
}
console.log(`probes agree: /alive 200, /health 503 degraded on port ${port}`)
