import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'

const require = createRequire(new URL('../desktop/package.json', import.meta.url))
const { chromium, expect } = require('@playwright/test')
if (process.platform !== 'win32') throw new Error('This test requires Windows WebView2')
const answer = 'MyGo 桌面联调成功'
const home = await mkdtemp(join(tmpdir(), 'agentnexus-mygo-'))
const workspace = join(home, '示例项目')
const attachment = join(workspace, '测试.txt')
await mkdir(workspace)
await writeFile(attachment, 'local attachment')
let finishReply
const feedbackChecked = new Promise(resolve => { finishReply = resolve })
let streaming = false
let completions = 0
const model = createServer(async (request, response) => {
  if (request.url.endsWith('/models')) {
    response.writeHead(200, { 'Content-Type': 'application/json' })
    response.end(JSON.stringify({ object: 'list', data: [{ id: 'preview-model', object: 'model' }] }))
    return
  }
  let body = ''
  for await (const part of request) body += part
  const data = JSON.parse(body || '{}')
  completions++
  const base = { id: 'preview', model: 'preview-model', created: 1 }
  const message = { role: 'assistant', content: data.messages?.some(m => JSON.stringify(m.content).includes('重启后继续')) ? '重启成功' : answer }
  if (data.stream) {
    response.writeHead(200, { 'Content-Type': 'text/event-stream' })
    for (const [delta, finish_reason] of [[message, null], [{}, 'stop']]) {
      const chunk = { ...base, object: 'chat.completion.chunk', choices: [{ index: 0, delta, finish_reason }] }
      response.write(`data: ${JSON.stringify(chunk)}\n\n`)
      if (completions === 1 && finish_reason === null) {
        streaming = true
        await feedbackChecked
      }
    }
    response.end('data: [DONE]\n\n')
  } else {
    response.writeHead(200, { 'Content-Type': 'application/json' })
    response.end(JSON.stringify({ ...base, object: 'chat.completion', choices: [{ index: 0, message, finish_reason: 'stop' }] }))
  }
})

async function checkIdleMotion(page) {
  const newChat = page.getByRole('button', { name: '新建聊天', exact: true })
  const border = page.locator('[data-beam]').filter({ has: newChat })
  const settled = () => expect.poll(() => border.evaluate(el => !el.matches('[data-active], [data-fading]'))).toBe(true)
  await expect(newChat).toBeVisible()
  await expect.poll(() => page.evaluate(() => document.getAnimations().filter(a => a.playState === 'running').length)).toBe(0)
  await settled()
  if (!await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)) {
    await page.mouse.move(0, 0)
    await newChat.hover()
    await expect(border).toHaveAttribute('data-active', '')
    await settled()
    await newChat.focus()
    await expect(border).toHaveAttribute('data-active', '')
    await settled()
    await expect(newChat).toBeFocused()
  }
  console.log('PASS MyGo idle animations settle')
}

async function listen(server) {
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  return `http://127.0.0.1:${server.address().port}`
}

const modelURL = await listen(model)
const reservation = createServer()
const debuggerURL = await listen(reservation)
const debugPort = reservation.address().port
await new Promise(resolve => reservation.close(resolve))
const app = spawn(fileURLToPath(new URL('./build/mygo-desktop.exe', import.meta.url)), [], {
  stdio: 'inherit',
  env: {
    ...process.env,
    AGENTNEXUS_MYGO_PROFILE: home,
    AGENTNEXUS_LLM_BASE_URL: `${modelURL}/v1`,
    AGENTNEXUS_LLM_API_KEY: 'local-test-only',
    AGENTNEXUS_LLM_MODEL_ID: 'preview-model',
    WEBVIEW2_USER_DATA_FOLDER: join(home, 'webview'),
    WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${debugPort}`,
  },
})
const exited = once(app, 'exit')
let browser, page
async function alive(port) {
  return fetch(`http://127.0.0.1:${port}/alive`, { signal: AbortSignal.timeout(1000) }).then(r => r.ok, () => false)
}
try {
  for (let i = 0; i < 200; i++) {
    if (app.exitCode !== null) throw new Error(`MyGo exited early with code ${app.exitCode}`)
    const targets = await fetch(`${debuggerURL}/json/list`).then(r => r.json(), () => [])
    if (targets.some(t => t.url.startsWith('http://mygo.localhost/'))) break
    await delay(100)
  }
  browser = await chromium.connectOverCDP(debuggerURL, { timeout: 5000 })
  const windows = () => browser.contexts().flatMap(ctx => ctx.pages())
  await expect.poll(() => windows().length, { timeout: 8000 }).toBeGreaterThan(0)
  page = windows()[0]
  await page.waitForURL('http://mygo.localhost/**', { timeout: 10000 })
  page.setDefaultTimeout(8000)
  page.on('pageerror', error => console.error(error.message))
  const input = page.getByRole('textbox', { name: '消息输入' })
  await expect(input).toBeVisible({ timeout: 30000 })
  console.log('WebView ready')
  await checkIdleMotion(page)
  const initial = await page.evaluate(() => window.electronAPI.getBackendStatus())
  assert.ok(initial.ready && await alive(initial.port))
  await page.evaluate(({ workspace, attachment }) => {
    const bridge = window.electronAPI
    bridge.pickDirectory = async () => workspace
    bridge.pickFiles = async () => (await bridge.statFiles([attachment])).map(f => ({ ...f, name: '测试.txt' }))
  }, { workspace, attachment })
  await page.getByRole('button', { name: '打开项目文件夹', exact: true }).click()
  await expect(page.getByRole('button', { name: `更换项目文件夹 ${workspace}` })).toBeVisible()
  await page.getByRole('button', { name: '添加附件' }).click()
  await expect(page.getByRole('button', { name: '移除附件 测试.txt' })).toBeVisible()
  await input.fill('请确认收到了附件')
  await page.getByRole('button', { name: '发送消息', exact: true }).click()
  try {
    await expect.poll(() => streaming, { timeout: 15000 }).toBe(true)
    const border = page.locator('[data-attachment-drop] + span[aria-hidden="true"]')
    await expect(input).toHaveAttribute('aria-busy', 'true')
    if (!await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)) {
      await expect(border).toBeVisible()
      await expect(border).toHaveCSS('pointer-events', 'none')
      await expect.poll(() => border.evaluate(el => el.getAnimations().some(a => a.playState === 'running'))).toBe(true)
      await input.focus()
      await expect(input).toBeFocused()
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await expect(border).toHaveCount(0)
      await expect(input).toBeFocused()
      await page.emulateMedia({ reducedMotion: 'no-preference' })
      await expect(border).toBeVisible()
    } else {
      await expect(border).toHaveCount(0)
    }
  } finally {
    finishReply()
  }
  await expect(page.getByText(answer, { exact: true })).toBeVisible({ timeout: 30000 })
  assert.ok(completions > 0)
  await expect(input).toHaveAttribute('aria-busy', 'false')
  await expect(page.locator('[data-attachment-drop] + span[aria-hidden="true"]')).toHaveCount(0)
  console.log('First turn complete, composer pulse stopped')
  const endpoint = `http://127.0.0.1:${initial.port}/api/runtime/shutdown`
  const denied = await fetch(endpoint, { method: 'POST', signal: AbortSignal.timeout(3000) })
  assert.equal(denied.status, 401)
  const authorization = async () => `Bearer ${await page.evaluate(() => new URL(window.electronAPI.transport.socketURL('/')).searchParams.get('api_key'))}`
  const stopped = await fetch(endpoint, { method: 'POST', headers: { Authorization: await authorization() }, signal: AbortSignal.timeout(3000) })
  assert.ok(stopped.ok)
  await expect.poll(() => alive(initial.port)).toBe(false)
  const restart = page.getByRole('button', { name: '重启后端' })
  await expect(restart).toBeVisible({ timeout: 12000 })
  const reconnected = page.waitForEvent('websocket', {
    predicate: socket => new URL(socket.url()).port !== String(initial.port), timeout: 15000,
  })
  console.log('Backend offline, requesting restart')
  await restart.click()
  await expect(restart).toBeHidden({ timeout: 15000 })
  const restarted = await page.evaluate(() => window.electronAPI.getBackendStatus())
  assert.ok(restarted.ready && await alive(restarted.port))
  const socket = await reconnected
  assert.equal(new URL(socket.url()).port, String(restarted.port))
  assert.equal(await page.evaluate(async () => (await window.electronAPI.getProjects()).lastProject), workspace)
  console.log('Connecting second turn')
  await input.fill('重启后继续')
  await page.getByRole('button', { name: '发送消息', exact: true }).click()
  await expect(page.getByText('重启成功', { exact: true })).toBeVisible({ timeout: 20000 })
  if (process.argv.includes('--crash')) {
    const auth = await authorization()
    app.kill()
    await exited
    try {
      await expect.poll(() => alive(restarted.port)).toBe(false)
    } finally {
      if (await alive(restarted.port)) {
        await fetch(`http://127.0.0.1:${restarted.port}/api/runtime/shutdown`, { method: 'POST', headers: { Authorization: auth }, signal: AbortSignal.timeout(3000) })
      }
    }
  } else {
    await page.getByRole('button', { name: '关闭窗口' }).click()
    await expect.poll(() => app.exitCode, { timeout: 12000 }).toBe(0)
    assert.ok(!await alive(restarted.port))
  }
  console.log('PASS MyGo WebView2, project, attachment, two authenticated turns, restart and', process.argv.includes('--crash') ? 'forced exit' : 'normal exit')
} catch (error) {
  if (page && !page.isClosed()) console.error((await page.locator('body').innerText({ timeout: 2000 })).slice(0, 500))
  throw error
} finally {
  if (app.exitCode === null && !app.signalCode && page && !page.isClosed()) {
    await page.evaluate(() => { void window.mygo.window.close() }).catch(() => {})
    await expect.poll(() => app.exitCode, { timeout: 8000 }).not.toBeNull().catch(() => {})
  }
  if (app.exitCode === null && !app.signalCode) app.kill()
  await exited
  await browser?.close()
  model.closeAllConnections()
  model.close()
  await rm(home, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 })
}
