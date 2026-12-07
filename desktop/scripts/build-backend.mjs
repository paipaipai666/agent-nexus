import { chmodSync, mkdirSync } from 'node:fs'
import { spawnSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '..', '..')
const goDir = path.join(root, 'go')
const outDir = path.join(root, 'desktop', 'backend')
mkdirSync(outDir, { recursive: true })

const targets = []
if (process.platform === 'darwin') {
  targets.push({ goos: 'darwin', goarch: 'amd64', name: 'agentnexus-x64' })
  targets.push({ goos: 'darwin', goarch: 'arm64', name: 'agentnexus-arm64' })
} else if (process.platform === 'win32') {
  targets.push({ goos: 'windows', goarch: 'amd64', name: 'agentnexus.exe' })
} else {
  targets.push({ goos: 'linux', goarch: 'amd64', name: 'agentnexus' })
}

for (const target of targets) {
  const output = path.join(outDir, target.name)
  const result = spawnSync('go', ['-C', goDir, 'build', '-trimpath', '-ldflags=-s -w', '-o', output, './cmd/agentnexus'], {
    cwd: root,
    env: {
      ...process.env,
      CGO_ENABLED: '0',
      GOOS: target.goos,
      GOARCH: target.goarch,
    },
    stdio: 'inherit',
  })
  if (result.status !== 0) process.exit(result.status ?? 1)
  if (target.goos !== 'windows') chmodSync(output, 0o755)
  console.log(`built ${path.relative(root, output)}`)
}
