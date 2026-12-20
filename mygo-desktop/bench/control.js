(async () => {
  const post = (label, data = {}) => fetch('http://127.0.0.1:CONTROL_PORT/result', {
    method: 'POST', mode: 'no-cors', body: JSON.stringify({label, data})
  })
  const wait = ms => new Promise(resolve => setTimeout(resolve, ms))
  const tasks = []
  for (const type of ['longtask', 'long-animation-frame']) {
    if (!PerformanceObserver.supportedEntryTypes.includes(type)) continue
    new PerformanceObserver(list => {
      for (const item of list.getEntries()) {
        tasks.push({type, start: item.startTime, duration: item.duration, renderStart: item.renderStart,
          scripts: item.scripts?.map(s => [s.invoker, s.sourceFunctionName, s.sourceCharPosition, s.duration])})
      }
    }).observe({type})
  }
  try {
    while (!desktopBench.ready) {
      if (performance.now() > 15000) throw Error('Input did not become ready')
      await wait(20)
    }
    await wait(SETTLE_DELAY)
    const animations = () => document.getAnimations().filter(a => a.playState === 'running').map(a => a.animationName)
    await post('idle', {ready:desktopBench.ready, navigation:desktopBench.navigation, dimensions:[innerWidth, innerHeight, devicePixelRatio], animations:animations()})
    await wait(IDLE_DELAY)
    for (let i = 1; i <= TURN_COUNT; i++) {
      const box = document.querySelector('textarea[aria-label="消息输入"]')
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(box, `对照测试第 ${i} 次。`)
      box.dispatchEvent(new Event('input', {bubbles:true}))
      await wait(150)
      await post(`start${i}`)
      const start = performance.now()
      const data = await desktopBench.stream()
      await post(`turn${i}`, {...data, start})
      await wait(600)
    }
    if (REST_DELAY > 0) {
      await wait(3000)
      await post('rest', {animations:animations()})
      await wait(REST_DELAY)
    }
    await post('done', {tasks, hidden:desktopBench.hidden, animations:animations()})
  } catch (error) {
    await post('failed', {error:String(error)})
  } finally {
    window.electronAPI.close()
  }
})()
