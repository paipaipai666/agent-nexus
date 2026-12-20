import { test, expect } from '@playwright/test'
import { _electron as electron, type ElectronApplication } from 'playwright'
import http from 'node:http'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'

const ANSWER = '冒烟测试回答'

function modelList(): string {
  return JSON.stringify({ object: 'list', data: [{ id: 'stub-model', object: 'model', owned_by: 'stub' }] })
}

function completion(): string {
  return JSON.stringify({
    id: 'stub-completion',
    object: 'chat.completion',
    created: Math.floor(Date.now() / 1000),
    model: 'stub-model',
    choices: [{ index: 0, message: { role: 'assistant', content: ANSWER }, finish_reason: 'stop' }],
    usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 },
  })
}

function stream(): string[] {
  const chunks = [
    { id: 'stub-completion', object: 'chat.completion.chunk', created: Math.floor(Date.now() / 1000), model: 'stub-model', choices: [{ index: 0, delta: { role: 'assistant', content: ANSWER }, finish_reason: null }] },
    { id: 'stub-completion', object: 'chat.completion.chunk', created: Math.floor(Date.now() / 1000), model: 'stub-model', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }], usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 } },
  ]
  return [...chunks.map(chunk => `data: ${JSON.stringify(chunk)}\n\n`), 'data: [DONE]\n\n']
}

async function startStub(): Promise<{ url: string; finishReply: () => void; close: () => Promise<void> }> {
  let finishReply!: () => void
  const released = new Promise<void>(resolve => { finishReply = resolve })
  const server = http.createServer((request, response) => {
    if (request.method === 'GET' && request.url?.endsWith('/models')) {
      response.writeHead(200, { 'Content-Type': 'application/json' })
      response.end(modelList())
      return
    }
    let raw = ''
    request.setEncoding('utf8')
    request.on('data', chunk => { raw += chunk })
    request.on('end', () => {
      let payload: Record<string, unknown> = {}
      try { payload = JSON.parse(raw) as Record<string, unknown> } catch { payload = {} }
      if (payload.stream) {
        response.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' })
        const [first, ...rest] = stream()
        response.write(first)
        void released.then(() => response.end(rest.join('')))
      } else {
        response.writeHead(200, { 'Content-Type': 'application/json' })
        response.end(completion())
      }
    })
  })
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve())
  })
  const address = server.address()
  const port = typeof address === 'object' && address ? address.port : 0
  return {
    url: `http://127.0.0.1:${port}/v1`,
    finishReply,
    close: () => new Promise<void>((resolve, reject) => server.close(error => error ? reject(error) : resolve())),
  }
}

test('real Electron renderer completes a turn against the real Go backend', async () => {
  const desktopRoot = path.resolve(__dirname, '..')
  const binary = path.join(desktopRoot, 'backend', process.platform === 'win32' ? 'agentnexus.exe' : 'agentnexus')
  if (!fs.existsSync(binary)) throw new Error(`Go backend binary not found at ${binary}; run npm run build:backend`)
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'agentnexus-electron-real-'))
  const profile = path.join(home, 'electron-profile')
  const workspace = path.join(home, 'sample-project')
  fs.mkdirSync(profile)
  fs.mkdirSync(workspace)
  const stub = await startStub()
  const port = 18765
  try {
    const existing = await fetch(`http://127.0.0.1:${port}/alive`)
    if (existing.ok) throw new Error(`port ${port} is already serving a backend`)
  } catch (error) {
    if (error instanceof Error && error.message.includes('already serving')) throw error
  }
  let app: ElectronApplication | undefined
  try {
    const env = {
      ...process.env,
      AGENTNEXUS_HOME: home,
      AGENTNEXUS_BACKEND_BINARY: binary,
      AGENTNEXUS_BACKEND_PORT: String(port),
      AGENTNEXUS_LLM_API_KEY: 'stub-key',
      AGENTNEXUS_LLM_BASE_URL: stub.url,
      AGENTNEXUS_LLM_MODEL_ID: 'stub-model',
    }
    delete env.VITE_DEV_SERVER_URL
    app = await electron.launch({ args: ['.', `--user-data-dir=${profile}`], cwd: desktopRoot, env })
    expect(await app.evaluate(({ app: electronApp }) => electronApp.getPath('userData'))).toBe(profile)
    await app.evaluate(({ dialog }, selectedPath) => {
      dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [selectedPath] })
    }, workspace)
    app.process().stdout?.on('data', chunk => console.log(`[electron] ${String(chunk).trim()}`))
    app.process().stderr?.on('data', chunk => console.error(`[electron] ${String(chunk).trim()}`))
    const page = await app.firstWindow()
    page.on('console', message => console.log(`[renderer:${message.type()}] ${message.text()}`))
    const input = page.getByRole('textbox', { name: '消息输入' })
    await expect(input).toBeVisible({ timeout: 60_000 })
    await expect.poll(async () => {
      try {
        const response = await fetch(`http://127.0.0.1:${port}/alive`)
        return response.status
      } catch {
        return 0
      }
    }, { timeout: 20_000, intervals: [250, 500, 1000] }).toBe(200)
    await page.emulateMedia({ reducedMotion: 'no-preference' })
    const newChat = page.getByRole('button', { name: '新建聊天', exact: true })
    const beam = page.locator('[data-beam]').filter({ has: newChat })
    const settled = () => expect.poll(() => beam.evaluate(el => !el.matches('[data-active], [data-fading]'))).toBe(true)
    await expect(newChat).toBeVisible()
    await settled()
    await newChat.focus()
    await expect(beam).toHaveAttribute('data-active', '')
    await settled()
    await expect(newChat).toBeFocused()
    await page.getByRole('button', { name: '打开项目文件夹', exact: true }).click()
    await expect(page.getByRole('button', { name: `更换项目文件夹 ${workspace}` })).toBeVisible()
    await input.fill('你好，做个自我介绍')
    await page.getByRole('button', { name: '发送消息', exact: true }).click()
    const border = page.locator('[data-attachment-drop] + span[aria-hidden="true"]')
    try {
      await expect(input).toHaveAttribute('aria-busy', 'true', { timeout: 20_000 })
      await expect(border).toBeVisible()
      await expect(border).toHaveCSS('pointer-events', 'none')
      await input.focus()
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await expect(border).toHaveCount(0)
      await expect(input).toBeFocused()
      await page.emulateMedia({ reducedMotion: 'no-preference' })
      await expect(border).toBeVisible()
    } finally {
      stub.finishReply()
    }
    await expect(page.getByText(ANSWER, { exact: true })).toBeVisible({ timeout: 120_000 })
    await expect(input).toHaveAttribute('aria-busy', 'false')
    await expect(border).toHaveCount(0)
  } finally {
    stub.finishReply()
    if (app) await app.close()
    await stub.close()
    fs.rmSync(home, { recursive: true, force: true })
  }
})
