async workspace => {
  const api = window.electronAPI
  const status = await api.getBackendStatus()
  if (!status.ready) throw Error('Backend unavailable')
  const wait = () => new Promise(resolve => setTimeout(resolve, 100))
  while (!document.querySelector('textarea[aria-label="消息输入"]')) await wait()
  if (!(await fetch('/alive')).ok) throw Error('Backend probe failed')
  const response = await fetch('/api/session', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ workspace }),
  })
  if (!response.ok) throw Error('Session creation failed')
  const { session_id } = await response.json()
  const socket = new WebSocket(api.transport.socketURL('/api/ws/agent/' + session_id))
  await new Promise((resolve, reject) => { socket.onopen = resolve; socket.onerror = reject })
  socket.close()
  await api.addProject(workspace)
  await api.close()
}
