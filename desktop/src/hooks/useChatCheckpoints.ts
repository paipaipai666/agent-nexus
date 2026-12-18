import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api, type VersionCheckpoint } from '../services/api'

type VersionStatus = Awaited<ReturnType<typeof api.getVersionStatus>>
type Move = 'undo' | 'redo'

export function useChatCheckpoints(
  sessionId: string | null,
  running: boolean,
  loadHistory: (options: { sessionId: string; reload: boolean }) => Promise<void>,
  notify: (message: string | null) => void,
) {
  const [status, setStatus] = useState<VersionStatus | null>(null)
  const [checkpoints, setCheckpoints] = useState<VersionCheckpoint[]>([])
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [revision, setRevision] = useState(0)
  const pending = useRef<object | null>(null)

  useLayoutEffect(() => {
    setStatus(null)
    setCheckpoints([])
    setOpen(false)
    setBusy(false)
    return () => { pending.current = null }
  }, [sessionId])

  useEffect(() => {
    if (!sessionId || running) return
    const controller = new AbortController()
    api.getVersionStatus(sessionId, controller.signal).then(next => {
      if (!controller.signal.aborted) setStatus(next.session_id === sessionId ? next : null)
    }).catch(() => { if (!controller.signal.aborted) setStatus(null) })
    return () => controller.abort()
  }, [sessionId, running, revision])

  useEffect(() => {
    if (!sessionId || !open) return
    const controller = new AbortController()
    api.getVersionLog(sessionId, 10, controller.signal).then(page => {
      if (controller.signal.aborted) return
      const rows = page.checkpoints ?? []
      if (rows.some(row => row.session_id && row.session_id !== sessionId)) throw new Error('会话不匹配')
      setCheckpoints(rows)
    }).catch(() => {
      if (!controller.signal.aborted) {
        setCheckpoints([])
        notify('检查点加载失败，请重新打开检查点列表。')
      }
    })
    return () => controller.abort()
  }, [sessionId, open, running, revision, notify])

  const move = useCallback(async (action: Move) => {
    if (!sessionId || running || pending.current) {
      notify('请等待当前操作结束。')
      return
    }
    const request = {}
    pending.current = request
    setBusy(true)
    notify(null)
    try {
      const result = await (action === 'undo' ? api.versionUndo(sessionId) : api.versionRedo(sessionId))
      if (pending.current !== request) return
      setRevision(value => value + 1)
      await loadHistory({ sessionId, reload: true })
      if (pending.current === request) return result.checkpoint?.id ?? 'ok'
    } catch (error) {
      if (pending.current !== request) return
      const label = action === 'undo' ? '撤销' : '重做'
      notify(`${label}失败：${error instanceof Error ? error.message : '请重试'}`)
    } finally {
      if (pending.current === request) {
        pending.current = null
        setBusy(false)
      }
    }
  }, [sessionId, running, notify, loadHistory])

  return { status, checkpoints, open, setOpen, busy, move }
}
