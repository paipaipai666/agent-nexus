import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { chmodSync, copyFileSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, symlinkSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(fileURLToPath(import.meta.url))
const desktop = resolve(root, '../desktop')
const build = join(root, 'build')
const output = join(build, 'packages')
const { version } = JSON.parse(readFileSync(join(desktop, 'package.json'), 'utf8'))
assert.match(version, /^\d+\.\d+\.\d+$/)
const win = process.platform === 'win32'
const mac = process.platform === 'darwin'
const ext = win ? '.exe' : ''
const host = join(build, 'mygo-desktop' + ext)
const backend = join(build, 'agentnexus' + ext)
const mark = join(desktop, 'public/agentnexus-mark.png')
const run = (cmd, args, options = {}) => execFileSync(cmd, args, { stdio: 'inherit', ...options })
const check = binary => run(process.execPath, [join(root, 'check.mjs'), binary])
const folder = path => { mkdirSync(path, { recursive: true }); return path }
const workspace = mkdtempSync(join(build, 'stage-'))
folder(output)
assert.equal(execFileSync(backend, ['version'], { encoding: 'utf8' }).trim(), `AgentNexus v${version}`)
assert.ok(existsSync(join(build, 'web/index.html')))

function stage(dir, exe) {
  folder(dirname(exe))
  copyFileSync(host, exe)
  const service = join(folder(join(dir, 'backend')), 'agentnexus' + ext)
  copyFileSync(backend, service)
  cpSync(join(build, 'web'), join(dir, 'web'), { recursive: true })
  if (!win) for (const file of [exe, service]) chmodSync(file, 0o755)
}

if (win) {
  const dir = join(workspace, 'AgentNexus')
  const exe = join(dir, 'AgentNexus.exe')
  stage(dir, exe)
  check(exe)
  run(process.execPath, ['node_modules/electron-builder/cli.js', '--prepackaged', dir, '--config', 'mygo-nsis.yml', '--win', 'nsis', '--x64', '--publish', 'never'], { cwd: desktop })
  const installer = join(output, `AgentNexus.Setup.${version}.exe`)
  assert.ok(existsSync(installer))
} else if (mac) {
  const image = folder(join(workspace, 'image'))
  const app = join(image, 'AgentNexus.app')
  const contents = join(app, 'Contents')
  const resources = folder(join(contents, 'Resources'))
  const exe = join(contents, 'MacOS/AgentNexus')
  stage(resources, exe)
  const icons = folder(join(workspace, 'AgentNexus.iconset'))
  for (const side of [16, 32, 128, 256, 512]) {
    for (const scale of [1, 2]) {
      const n = String(side * scale)
      run('sips', ['-z', n, n, mark, '--out', join(icons, `icon_${side}x${side}${scale === 2 ? '@2x' : ''}.png`)])
    }
  }
  run('iconutil', ['-c', 'icns', icons, '-o', join(resources, 'AgentNexus.icns')])
  const keys = { CFBundleIdentifier: 'com.agentnexus.desktop', CFBundleName: 'AgentNexus', CFBundleExecutable: 'AgentNexus', CFBundleIconFile: 'AgentNexus.icns', CFBundlePackageType: 'APPL', CFBundleVersion: version, CFBundleShortVersionString: version, LSMinimumSystemVersion: '13.0' }
  writeFileSync(join(contents, 'Info.plist'), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>${Object.entries(keys).map(([key, value]) => `<key>${key}</key><string>${value}</string>`).join('')}<key>NSHighResolutionCapable</key><true/><key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict></dict></plist>`)
  run('plutil', ['-lint', join(contents, 'Info.plist')])
  run('codesign', ['--force', '--sign', '-', join(resources, 'backend/agentnexus')])
  run('codesign', ['--force', '--sign', '-', app])
  run('codesign', ['--verify', '--deep', '--strict', app])
  symlinkSync('/Applications', join(image, 'Applications'))
  const dmg = join(output, `AgentNexus-${version}${process.arch === 'arm64' ? '-arm64' : ''}.dmg`)
  run('hdiutil', ['create', '-volname', 'AgentNexus', '-srcfolder', image, '-ov', '-format', 'UDZO', dmg])
  run('hdiutil', ['verify', dmg])
  const mount = folder(join(workspace, 'mounted'))
  run('hdiutil', ['attach', dmg, '-readonly', '-nobrowse', '-mountpoint', mount])
  try {
    const mounted = join(mount, 'AgentNexus.app/Contents')
    const icon = execFileSync('plutil', ['-extract', 'CFBundleIconFile', 'raw', '-o', '-', join(mounted, 'Info.plist')], { encoding: 'utf8' }).trim()
    assert.equal(icon, 'AgentNexus.icns')
    assert.deepEqual(readFileSync(join(mounted, 'Resources', icon)), readFileSync(join(resources, icon)))
    run('iconutil', ['-c', 'iconset', join(mounted, 'Resources', icon), '-o', join(workspace, 'verified.iconset')])
    check(join(mounted, 'MacOS/AgentNexus'))
  } finally { run('hdiutil', ['detach', mount]) }
} else {
  assert.equal(process.platform, 'linux')
  assert.equal(process.arch, 'x64')
  const rootfs = join(workspace, 'deb')
  const dir = folder(join(rootfs, 'opt/agentnexus'))
  stage(dir, join(dir, 'agentnexus-desktop'))
  const entry = `[Desktop Entry]\nType=Application\nName=AgentNexus\nExec=agentnexus-desktop\nIcon=agentnexus\nTerminal=false\nCategories=Utility;\n`
  writeFileSync(join(folder(join(rootfs, 'usr/share/applications')), 'agentnexus.desktop'), entry)
  copyFileSync(mark, join(folder(join(rootfs, 'usr/share/pixmaps')), 'agentnexus.png'))
  symlinkSync('/opt/agentnexus/agentnexus-desktop', join(folder(join(rootfs, 'usr/bin')), 'agentnexus-desktop'))
  writeFileSync(join(folder(join(rootfs, 'DEBIAN')), 'control'), `Package: agentnexus-desktop\nVersion: ${version}\nArchitecture: amd64\nMaintainer: AgentNexus <2921839932@qq.com>\nDepends: libgtk-4-1 (>= 4.14), libwebkitgtk-6.0-4\nDescription: AgentNexus desktop client for the local Go agent\n`)
  const policy = join(folder(join(rootfs, 'etc/apparmor.d')), 'agentnexus-desktop')
  copyFileSync(join(root, 'agentnexus.apparmor'), policy)
  const postinst = join(rootfs, 'DEBIAN/postinst')
  writeFileSync(postinst, `#!/bin/sh
set -e
if [ -f /etc/apparmor.d/abi/4.0 ] && [ -e /proc/sys/kernel/apparmor_restrict_unprivileged_userns ] && command -v apparmor_parser >/dev/null; then
  apparmor_parser -r /etc/apparmor.d/agentnexus-desktop
fi
`, { mode: 0o755 })
  const deb = join(output, `agentnexus-desktop_${version}_amd64.deb`)
  run('dpkg-deb', ['--build', '--root-owner-group', rootfs, deb])
  const unpacked = join(workspace, 'unpacked')
  run('dpkg-deb', ['-x', deb, unpacked])
  assert.equal(readFileSync(join(unpacked, 'usr/share/applications/agentnexus.desktop'), 'utf8'), entry)
  assert.deepEqual(readFileSync(join(unpacked, 'usr/share/pixmaps/agentnexus.png')), readFileSync(mark))
  check(join(unpacked, 'opt/agentnexus/agentnexus-desktop'))
  const appdir = join(workspace, 'AppDir')
  cpSync(dir, appdir, { recursive: true })
  symlinkSync('agentnexus-desktop', join(appdir, 'AppRun'))
  writeFileSync(join(appdir, 'agentnexus.desktop'), entry)
  copyFileSync(mark, join(appdir, 'agentnexus.png'))
  symlinkSync('agentnexus.png', join(appdir, '.DirIcon'))
  const runtime = join(workspace, 'runtime')
  run('curl', ['-fsSL', '--retry', '3', '-H', 'Accept: application/octet-stream', 'https://api.github.com/repos/AppImage/type2-runtime/releases/assets/657374641', '-o', runtime])
  const bytes = readFileSync(runtime)
  assert.equal(createHash('sha256').update(bytes).digest('hex'), '617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46')
  const squash = join(workspace, 'filesystem')
  run('mksquashfs', [appdir, squash, '-root-owned', '-noappend', '-comp', 'zstd'])
  const image = join(output, `AgentNexus-${version}.AppImage`)
  writeFileSync(image, Buffer.concat([bytes, readFileSync(squash)]), { mode: 0o755 })
  run(image, ['--appimage-extract'], { cwd: workspace })
  assert.equal(readFileSync(join(workspace, 'squashfs-root/agentnexus.desktop'), 'utf8'), entry)
  assert.deepEqual(readFileSync(join(workspace, 'squashfs-root/.DirIcon')), readFileSync(mark))
  check(join(workspace, 'squashfs-root/AppRun'))
}
