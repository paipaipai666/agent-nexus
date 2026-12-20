import { importDesktopStorage } from './services/desktopStorage'

async function start() {
  const read = window.electronAPI?.legacyStorage
  if (read) {
    try {
      await importDesktopStorage(localStorage, read)
    } catch {
      const status = document.querySelector('.startup-status')
      if (status) {
        status.textContent = '未能导入旧版草稿和偏好。请关闭旧版后重试，或继续并在下次启动时再次尝试。'
        const retry = document.createElement('button')
        retry.textContent = '重试'
        retry.onclick = () => location.reload()
        const skip = document.createElement('button')
        skip.textContent = '继续'
        skip.onclick = () => { void import('./main') }
        status.after(retry, skip)
        return
      }
    }
  }
  await import('./main')
}

void start()
