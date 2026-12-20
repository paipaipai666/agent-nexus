import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

const home = await mkdtemp(join(tmpdir(), 'agentnexus-package-'))
const binary = resolve(process.argv[2])
const env = { ...process.env, AGENTNEXUS_MYGO_PROFILE: home, WEBVIEW2_USER_DATA_FOLDER: join(home, 'webview') }
delete env.WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS
const app = spawn(binary, ['--smoke-test'], { env, stdio: 'inherit', timeout: 75000 })
try {
  const [code, signal] = await once(app, 'exit')
  assert.equal(code, 0, `host exited with ${code ?? signal}`)
  const state = JSON.parse(await readFile(join(home, 'workspace.json'), 'utf8'))
  assert.equal(state.lastProject, home)
  console.log('PASS packaged WebView, React, Go, HTTP POST, authenticated WebSocket and shutdown')
} finally {
  await rm(home, { recursive: true, force: true, maxRetries: 15, retryDelay: 200 })
}
