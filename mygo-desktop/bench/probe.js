(() => {
  const input = () => document.querySelector('textarea[aria-label="消息输入"]')
  const chat = () => document.querySelector('[data-testid="chat-scroll"]')
  const frame = () => new Promise(resolve => requestAnimationFrame(resolve))
  const probe = window.desktopBench = { navigation: performance.timeOrigin, hidden: [] }
  document.addEventListener('visibilitychange', () => probe.hidden.push([performance.now(), document.visibilityState]))
  const observer = new MutationObserver(async () => {
    if (!input()) return
    observer.disconnect()
    probe.mounted = performance.now()
    await frame()
    await frame()
    const box = input()
    if (box && !box.disabled && box.getClientRects().length && document.visibilityState === 'visible') {
      probe.ready = performance.now()
    }
  })
  observer.observe(document, { childList: true, subtree: true })

  probe.stream = async () => {
    const box = input()
    const send = document.querySelector('button[aria-label="发送消息"]')
    if (send.disabled) throw Error('Send disabled')
    const start = performance.now()
    const frames = [], changes = []
    let last = 0
    send.click()
    while (performance.now() - start < 15000) {
      await frame()
      const now = performance.now() - start
      frames.push(now)
      const text = chat().textContent
      const segments = text.split('benchpart').length - 1
      if (segments !== last) changes.push([now, segments])
      last = segments
      if (text.includes('ENDREPLY') && box.getAttribute('aria-busy') === 'false') {
        await frame()
        return {frames, changes, elapsed: performance.now() - start}
      }
    }
    throw Error('Missing streamed reply')
  }

  probe.history = async count => {
    const start = performance.now()
    location.hash = '#/chat/bench-history'
    const pages = []
    while (performance.now() - start < 30000) {
      await frame()
      const panel = chat()
      const n = panel?.textContent.split('HISTROW').length - 1
      if (n > (pages.at(-1)?.[0] ?? 0)) pages.push([n, performance.now() - start])
      if (n === count) {
        await frame()
        await frame()
        return {pages, elapsed: performance.now() - start, height: panel.scrollHeight}
      }
      const older = [...panel.querySelectorAll('button')].find(el => el.textContent === '加载更早的消息')
      if (older && !older.disabled) older.click()
    }
    throw Error('History incomplete ' + JSON.stringify(pages))
  }

  probe.scroll = async () => {
    const panel = chat()
    const height = panel.scrollHeight - panel.clientHeight
    if (height < 5000) throw Error('History too short')
    panel.scrollTop = 0
    const start = await frame()
    const frames = [0]
    let position = 0, distance = 0
    while (frames.at(-1) < 4000) {
      const elapsed = (await frame()) - start
      frames.push(elapsed)
      panel.scrollTop = height * (1 - Math.abs(Math.min(2, elapsed / 2000) - 1))
      distance += Math.abs(panel.scrollTop - position)
      position = panel.scrollTop
    }
    if (distance < 1.8 * height) throw Error('Incomplete scroll')
    return {frames, height, distance}
  }
})()
