const args = process.argv.slice(2)
function option(name, fallback) {
  const index = args.indexOf(name)
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback
}
const port = Number(option('--port', '18798'))
const message = option('--message', '你好，做个自我介绍')
const expected = option('--answer', '冒烟测试回答')
const startupTimeout = Number(option('--startup-timeout', '120')) * 1000
const turnTimeout = Number(option('--turn-timeout', '180')) * 1000
const base = `http://127.0.0.1:${port}`

async function call(path, payload, timeout) {
  const response = await fetch(`${base}${path}`, {
    method: payload === undefined ? 'GET' : 'POST',
    headers: payload === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: payload === undefined ? undefined : JSON.stringify(payload),
    signal: AbortSignal.timeout(timeout),
  })
  const body = await response.text()
  if (!response.ok) throw new Error(`${path} returned ${response.status}: ${body.slice(0, 400)}`)
  return JSON.parse(body)
}

const deadline = Date.now() + startupTimeout
for (;;) {
  try {
    const response = await fetch(`${base}/alive`, { signal: AbortSignal.timeout(2000) })
    if (response.ok) break
  } catch {}
  if (Date.now() >= deadline) throw new Error(`server at ${base} never answered /alive`)
  await new Promise(resolve => setTimeout(resolve, 500))
}

const session = await call('/api/session', {}, 10_000)
const result = await call('/api/chat', { session_id: session.session_id, content: message }, turnTimeout)
const answer = result.answer ?? ''
if (result.status !== 'finished') throw new Error(`turn did not finish: status=${JSON.stringify(result.status)} answer=${answer.slice(0, 400)}`)
if (answer.trim() !== expected) throw new Error(`turn answered ${JSON.stringify(answer.slice(0, 400))}, expected ${JSON.stringify(expected)}`)
console.log(`packaged turn finished with the stubbed answer on run ${result.run_id}`)
