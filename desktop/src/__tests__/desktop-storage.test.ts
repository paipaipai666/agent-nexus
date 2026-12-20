import { expect, it, vi } from 'vitest'
import { importDesktopStorage } from '../services/desktopStorage'

it('imports a legacy profile once and respects newer local changes and deletions', async () => {
  localStorage.clear()
  localStorage.setItem('agentnexus-theme', 'dark')
  const read = vi.fn().mockResolvedValue({ 'agentnexus-theme': 'light', 'agentnexus.chat-drafts.v1': '中文' })
  await importDesktopStorage(localStorage, read)
  expect(localStorage.getItem('agentnexus-theme')).toBe('dark')
  expect(localStorage.getItem('agentnexus.chat-drafts.v1')).toBe('中文')
  localStorage.removeItem('agentnexus.chat-drafts.v1')
  await importDesktopStorage(localStorage, read)
  expect(read).toHaveBeenCalledTimes(1)
  expect(localStorage.getItem('agentnexus.chat-drafts.v1')).toBeNull()
})

it('allows retry after a failed import', async () => {
  localStorage.clear()
  const read = vi.fn().mockRejectedValueOnce(new Error('locked')).mockResolvedValue({ 'agentnexus-theme': 'light' })
  await expect(importDesktopStorage(localStorage, read)).rejects.toThrow('locked')
  await importDesktopStorage(localStorage, read)
  expect(localStorage.getItem('agentnexus-theme')).toBe('light')
})
