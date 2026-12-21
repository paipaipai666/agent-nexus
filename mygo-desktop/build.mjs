import { execFileSync } from 'node:child_process'
import { mkdirSync, readFileSync, unlinkSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(fileURLToPath(import.meta.url))
const desktop = resolve(root, '../desktop')
const output = join(root, 'build')
const suffix = process.platform === 'win32' ? '.exe' : ''
mkdirSync(output, { recursive: true })

function build(directory, target, name) {
  const gui = process.platform === 'win32' && name === 'mygo-desktop'
  const flags = gui ? '-s -w -H=windowsgui' : '-s -w'
  execFileSync('go', ['build', '-trimpath', `-ldflags=${flags}`, '-o', join(output, name + suffix), target], {
    cwd: directory, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0' },
  })
}

execFileSync(process.execPath, ['node_modules/vite/bin/vite.js', 'build', '--mode', 'mygo', '--config', 'vite.e2e.config.ts', '--outDir', join(output, 'web'), '--emptyOutDir'], {
  cwd: desktop, stdio: 'inherit',
})
build(resolve(root, '../go'), './cmd/agentnexus', 'agentnexus')
function buildHost() {
  if (process.platform !== 'win32') return build(root, '.', 'mygo-desktop')
  const { version } = JSON.parse(readFileSync(join(desktop, 'package.json'), 'utf8'))
  const mark = join(desktop, 'public/agentnexus-mark.png')
  const object = join(root, 'agentnexus_windows.syso')
  const resources = execFileSync('go', ['run', './cmd/winresources', mark, version], { cwd: root })
  writeFileSync(object, resources, { flag: 'wx' })
  try {
    build(root, '.', 'mygo-desktop')
  } finally {
    unlinkSync(object)
  }
}

buildHost()
if (process.argv.includes('--run')) {
  execFileSync(join(output, 'mygo-desktop' + suffix), [], {
    stdio: 'inherit', env: { ...process.env, AGENTNEXUS_MYGO_PROFILE: join(output, 'development-profile') },
  })
}
