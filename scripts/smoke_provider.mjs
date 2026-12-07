import http from 'node:http'

const args = process.argv.slice(2)
const portIndex = args.indexOf('--port')
const port = portIndex >= 0 ? Number(args[portIndex + 1]) : 18801
const answer = '冒烟测试回答'

function json(response, payload) {
  const body = JSON.stringify(payload)
  response.writeHead(200, { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) })
  response.end(body)
}

function stream(response) {
  const created = Math.floor(Date.now() / 1000)
  const chunks = [
    { id: 'stub-completion', object: 'chat.completion.chunk', created, model: 'stub-model', choices: [{ index: 0, delta: { role: 'assistant', content: answer }, finish_reason: null }] },
    { id: 'stub-completion', object: 'chat.completion.chunk', created, model: 'stub-model', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }], usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 } },
  ]
  const body = chunks.map(chunk => `data: ${JSON.stringify(chunk)}\n\n`).join('') + 'data: [DONE]\n\n'
  response.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache', 'Content-Length': Buffer.byteLength(body) })
  response.end(body)
}

const server = http.createServer((request, response) => {
  if (request.method === 'GET' && request.url?.endsWith('/models')) {
    json(response, { object: 'list', data: [{ id: 'stub-model', object: 'model', owned_by: 'stub' }] })
    return
  }
  let raw = ''
  request.setEncoding('utf8')
  request.on('data', chunk => { raw += chunk })
  request.on('end', () => {
    let payload = {}
    try { payload = JSON.parse(raw) } catch { payload = {} }
    if (payload.stream) {
      stream(response)
      return
    }
    json(response, {
      id: 'stub-completion',
      object: 'chat.completion',
      created: Math.floor(Date.now() / 1000),
      model: payload.model ?? 'stub-model',
      choices: [{ index: 0, message: { role: 'assistant', content: answer }, finish_reason: 'stop' }],
      usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 },
    })
  })
})

server.listen(port, '127.0.0.1', () => {
  console.log(`stub completions on http://127.0.0.1:${port}/v1`)
})
process.on('SIGTERM', () => server.close(() => process.exit(0)))
process.on('SIGINT', () => server.close(() => process.exit(0)))
