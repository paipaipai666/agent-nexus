import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import MemoryPage from '../pages/MemoryPage'

vi.mock('../components/session/SessionProvider', () => ({ useSession: () => ({ sessionId: 'sid' }) }))

afterEach(() => vi.unstubAllGlobals())

it('shows the shared destination and all tags before publishing a project note', async () => {
  const calls = renderPage([{id: 9, scope: 'project', kind: 'decision', content: '使用本地配置', source: 'session:sid', source_ids: 'null', context: 'dev-only'}])
  expect(await screen.findByText(/可能随仓库共享/)).toBeInTheDocument()
  expect(screen.getByText(/dev-only/)).toBeInTheDocument()
  expect(screen.queryByText(/来源 null/)).toBeNull()
  await userEvent.click(screen.getByRole('button', {name:'拒绝'}))
  expect(calls.some(c => c.url.endsWith('/pending/9/reject?session_id=sid'))).toBe(true)
})

function renderPage(pending: unknown[] = [{ id: 8, scope: 'user', kind: 'reply.language', content: 'English', source: 'preference' }]) {
  const calls: { url: string, method: string, body?: unknown }[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, method: init.method ?? 'GET', body: init.body ? JSON.parse(String(init.body)) : undefined })
    const result = url.includes('/preferences') ? {
      preferences: [{ key: 'reply.language', scope: 'user', body: '中文', revision: 'old' }],
      usage: { revisions: ['old'] }, workspace: '/work', read: true, write: true,
      pending,
    } : { messages: [], memories: [] }
    return new Response(JSON.stringify(result))
  }))
  render(<MemoryPage />)
  return calls
}

it('shows the previous preference before approval and binds it to the current session', async () => {
  const calls = renderPage()
  const user = userEvent.setup()
  expect(await screen.findByText('上轮已提供给模型')).toBeInTheDocument()
  expect(screen.getByText('将替换「中文」')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: '确认偏好' }))
  await waitFor(() => expect(calls.some(c => c.url.endsWith('/pending/8/approve?session_id=sid') && c.method === 'POST')).toBe(true))
  await user.click(screen.getByLabelText('读取记忆'))
  await waitFor(() => expect(calls).toContainEqual(expect.objectContaining({method:'PATCH',body:{read:false,write:true}})))
})

it('checks byte limits and sends the revision when editing a preference', async () => {
  const calls = renderPage()
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: '编辑' }))
  const field = screen.getByLabelText('偏好内容')
  await user.clear(field)
  await user.paste('中'.repeat(43))
  expect(screen.getByRole('button', { name: '保存修改' })).toBeDisabled()
  await user.clear(field)
  await user.type(field, '简短回答')
  await user.click(screen.getByRole('button', { name: '保存修改' }))
  await waitFor(() => expect(calls).toContainEqual(expect.objectContaining({method:'PUT',body:expect.objectContaining({body:'简短回答',revision:'old'})})))
})
