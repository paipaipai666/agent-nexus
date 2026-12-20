(() => {
  const { call, on, window: controls } = window.mygo
  const listeners = new Set()
  let connection
  let failure

  function notify(message) {
    failure = message
    for (const listener of listeners) listener(message)
  }

  async function connect(method) {
    try {
      connection = await call(method)
      failure = undefined
      return { ready: true, port: connection.port }
    } catch (error) {
      connection = undefined
      notify(String(error))
      return { ready: false, port: 0, error: failure }
    }
  }

  let pending = connect('Desktop.Connect')
  window.electronAPI = {
    legacyStorage: () => call('Desktop.LegacyStorage'),
    minimize: controls.minimize,
    maximize: controls.toggleMaximize,
    close: controls.close,
    pickDirectory: () => call('Files.PickDirectory'),
    pickFiles: () => call('Files.PickFiles'),
    statFiles: paths => call('Files.Stat', paths),
    onFileDrop: listener => on('mygo:file-drop', listener),
    getProjects: () => call('Projects.List'),
    addProject: path => call('Projects.Add', path),
    removeProject: path => call('Projects.Remove', path),
    setLastProject: path => call('Projects.Select', path),
    async getBackendStatus() {
      await pending
      return { ready: await call('Desktop.Running'), port: connection?.port ?? 0, error: failure }
    },
    restartBackend() {
      pending = connect('Desktop.Restart')
      return pending
    },
    onBackendError(listener) {
      listeners.add(listener)
      if (failure) listener(failure)
      return () => listeners.delete(listener)
    },
    transport: {
      httpBase: '',
      socketURL(path) {
        const url = new URL(`ws://127.0.0.1:${connection.port}${path}`)
        url.searchParams.set('api_key', connection.auth_token)
        return url.href
      },
    },
  }
})()
