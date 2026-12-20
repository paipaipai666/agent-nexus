import { useCallback, useLayoutEffect, useRef, useState, type DragEvent } from 'react'
import { mimeForPath, type AttachmentRef } from '../services/api'
import { getChatDraft, type ChatDraft } from '../services/chatDrafts'

type FileCandidate = Pick<AttachmentRef, 'path' | 'name' | 'size'>

export function useChatAttachments(
  draftKey: string,
  setAttachments: (update: (files: AttachmentRef[]) => AttachmentRef[]) => void,
  notify: (message: string) => void,
) {
  const [dragOver, setDragOver] = useState(false)
  const [deadPaths, setDeadPaths] = useState(new Set<string>())
  const generation = useRef(0)

  const resetAttachments = useCallback(() => {
    generation.current++
    setDeadPaths(new Set())
    setDragOver(false)
  }, [])

  useLayoutEffect(() => {
    resetAttachments()
    return () => { generation.current++ }
  }, [draftKey, resetAttachments])

  async function addFiles(candidates: FileCandidate[], request: number) {
    const bridge = window.electronAPI
    if (!bridge || request !== generation.current) return
    const existing = new Set(getChatDraft(draftKey).attachments.map(file => file.path))
    const fresh = new Map(candidates.filter(file => file.path && !existing.has(file.path)).map(file => [file.path, file]))
    if (!fresh.size) return
    try {
      const stats = await bridge.statFiles([...fresh.keys()])
      if (request !== generation.current) return
      const sizes = new Map(stats.filter(stat => stat.ok).map(stat => [stat.path, stat.size]))
      const accepted: AttachmentRef[] = []
      const rejected: string[] = []
      for (const file of fresh.values()) {
        const size = sizes.get(file.path)
        if (size === undefined) rejected.push(file.name)
        else accepted.push({ ...file, size, mime: mimeForPath(file.path) })
      }
      if (rejected.length) notify(`附件不可用（不存在或是文件夹）: ${rejected.join(', ')}`)
      if (accepted.length) setAttachments(previous => {
        const paths = new Set(previous.map(file => file.path))
        return [...previous, ...accepted.filter(file => !paths.has(file.path))]
      })
    } catch {
      if (request === generation.current) notify('无法检查附件，请重新选择。')
    }
  }

  async function handlePickFiles() {
    const request = generation.current
    try {
      const picked = await window.electronAPI?.pickFiles()
      if (picked) await addFiles(picked, request)
    } catch {
      if (request === generation.current) notify('无法打开文件选择器，请重试。')
    }
  }

  useLayoutEffect(() => window.electronAPI?.onFileDrop?.(({ paths, x, y }) => {
    if (!document.elementFromPoint(x, y)?.closest('[data-attachment-drop]')) return
    setDragOver(false)
    const files = paths.map(path => ({ path, name: path.split(/[\\/]/).pop() || path, size: 0 }))
    void addFiles(files, generation.current)
  }), [draftKey])

  function handleDrop(event: DragEvent) {
    event.preventDefault()
    setDragOver(false)
    const getPath = window.electronAPI?.getPathForFile
    if (!getPath) return
    const files = Array.from(event.dataTransfer.files, file => ({
      path: getPath(file), name: file.name, size: file.size,
    }))
    void addFiles(files, generation.current)
  }

  async function validateAttachments(draft: ChatDraft): Promise<string | null> {
    const request = generation.current
    const files = draft.attachments
    try {
      const stats = await window.electronAPI?.statFiles(files.map(file => file.path))
      if (!stats) return '无法检查附件，草稿已保留，请重试。'
      if (request !== generation.current || draft !== getChatDraft(draftKey)) return '附件检查期间草稿发生了变化，请再次发送。'
      const valid = new Set(stats.filter(stat => stat.ok).map(stat => stat.path))
      const missing = files.filter(file => !valid.has(file.path))
      setDeadPaths(new Set(missing.map(file => file.path)))
      if (!missing.length) return null
      const names = missing.map(file => file.name).join(', ')
      if (draftKey.startsWith('session:')) notify(`附件已失效: ${names}。已阻止发送，请移除失效附件后重试。`)
      return `附件已失效：${names}。请移除或重新选择后发送。`
    } catch {
      return '无法检查附件，草稿已保留，请重试。'
    }
  }

  function removeAttachment(path: string) {
    setAttachments(previous => previous.filter(file => file.path !== path))
    setDeadPaths(previous => {
      const next = new Set(previous)
      next.delete(path)
      return next
    })
  }

  return { dragOver, setDragOver, deadPaths, handlePickFiles, handleDrop, validateAttachments, removeAttachment, resetAttachments }
}
