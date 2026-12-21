import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

const binary = resolve(process.argv[2])
if (process.platform === 'win32') {
  execFileSync('go', ['test', '-count=1', '-run', '^TestWindowsDesktopResources$', '.'], {
    cwd: import.meta.dirname, stdio: 'inherit', env: { ...process.env, AGENTNEXUS_TEST_EXE: binary },
  })
}
const home = await mkdtemp(join(tmpdir(), 'agentnexus-package-'))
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
