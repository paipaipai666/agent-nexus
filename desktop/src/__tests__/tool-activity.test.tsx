import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { parseSubagentEvent } from '../services/subagentWorkspace'
import ToolGroup from '../components/chat/ToolGroup'
import type { Message } from '../components/session/SessionManager'

const read = (id: string, status: Message['toolStatus'] = 'done'): Message => ({
  id, role: 'tool', timestamp: new Date(), toolName: 'file_read', toolStatus: status,
  toolArgs: { path: `src/${id}.ts` }, content: '', toolResult: status === 'running' ? undefined : `output ${id}`,
})
const group = (...msgs: Message[]) => <ToolGroup msgs={msgs} mcpNames={{}} />
it('preserves subagent arguments and errors without inventing a duration', () => {
  const event = { subagent_id: 'child', tool_name: 'file_read', tool_call_id: 'a' }
  expect(parseSubagentEvent({ ...event, kind: 'tool_call', arguments: { path: 'src/a.ts' } })).toMatchObject({ args: { path: 'src/a.ts' } })
  expect(parseSubagentEvent({ ...event, kind: 'tool_result', error: true })).toMatchObject({ error: true, duration: undefined })
  expect(parseSubagentEvent({ ...event, kind: 'tool_result', result: { patch: '+new' } })).toMatchObject({ result: '+new' })
})

afterEach(cleanup)

it('collapses a successful batch into an action summary, but preserves a single row', () => {
  const { rerender } = render(group(read('app'), read('api')))
  const batch = screen.getByRole('button', { name: /读取 2 个文件/ })
  expect(batch).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText('src/app.ts')).toBeNull()
  fireEvent.click(batch)
  expect(screen.getByText('src/app.ts')).toBeVisible()
  rerender(group(read('api')))
  expect(screen.getAllByRole('button')).toHaveLength(1)
  fireEvent.click(screen.getByRole('button', { name: /读取.*src\/api.ts/ }))
  expect(screen.getByText('output api')).toBeVisible()
  fireEvent.click(screen.getByText('调用参数'))
  expect(screen.getByText(/"path"/)).toBeVisible()
})

it('keeps inspected output open when the batch finishes and surfaces failures even if folded', () => {
  const { rerender } = render(group(read('a'), read('b', 'running')))
  fireEvent.click(screen.getByRole('button', { name: /src\/b.ts.*执行中/ }))
  rerender(group(read('a'), read('b')))
  expect(screen.getByText('output b')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: /读取 2 个文件/ }))
  rerender(group(read('a'), read('b'), read('c', 'error')))
  expect(screen.getByText('1 次失败')).toBeVisible()
})

it('shows the filename at the end of a deep path and preserves full shell output', () => {
  const path = `${'long-folder/'.repeat(12)}index.ts`
  const { rerender } = render(group({ ...read('a'), toolArgs: { path } }))
  expect(screen.getByRole('button', { name: /index.ts/ })).toBeVisible()
  rerender(group({ ...read('b', 'error'), toolName: 'shell_exec', toolArgs: { command: 'npm test' }, toolResult: 'failed\nexit_code: 1' }))
  fireEvent.click(screen.getByRole('button', { name: /运行.*npm test.*失败/ }))
  expect(screen.getByText(/exit_code: 1/)).toBeVisible()
})
