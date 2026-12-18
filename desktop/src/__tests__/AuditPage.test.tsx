import { beforeEach, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { api } from '../services/api'
import AuditPage from '../pages/AuditPage'

const session = vi.hoisted(() => ({ sessionId: 'a' as string | null }))
vi.mock('../components/session/SessionProvider', () => ({ useSession: () => session }))
vi.mock('../services/api', () => ({ api: { getAudit: vi.fn() } }))

const base = {
  tool_name: 'shell_exec', caller: 'react_agent', params: '{}', result_summary: '',
  duration_ms: 12, hitl_triggered: false, error: null, timestamp: 1,
}

beforeEach(() => {
  vi.resetAllMocks()
  session.sessionId = 'a'
})

it('does not query a global log without an active session', () => {
  session.sessionId = null
  render(<AuditPage />)
  expect(api.getAudit).not.toHaveBeenCalled()
  expect(screen.getByText(/选择会话/)).toBeInTheDocument()
})

it('clears previous records and ignores late responses when switching sessions', async () => {
  let resolveOld!: (value: Awaited<ReturnType<typeof api.getAudit>>) => void
  vi.mocked(api.getAudit)
    .mockResolvedValueOnce({ session_id: 'a', count: 1, entries: [base] })
    .mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
    .mockResolvedValueOnce({ session_id: 'b', count: 1, entries: [{ ...base, tool_name: 'file_read' }] })
  const { rerender } = render(<AuditPage />)
  await screen.findByText('by react_agent')
  fireEvent.click(screen.getByRole('button', { name: /刷新/ }))
  await waitFor(() => expect(api.getAudit).toHaveBeenCalledTimes(2))
  session.sessionId = 'b'
  rerender(<AuditPage />)
  expect(screen.queryAllByText('shell_exec')).toHaveLength(0)
  await waitFor(() => expect(api.getAudit).toHaveBeenLastCalledWith('b', 50, undefined, expect.any(AbortSignal)))
  await act(async () => resolveOld({ session_id: 'a', count: 1, entries: [base] }))
  expect(screen.queryAllByText('shell_exec')).toHaveLength(0)
  expect(screen.getAllByText('file_read').length).toBeGreaterThan(0)
})

it('rejects mismatched replies and retries without exposing raw response data', async () => {
  vi.mocked(api.getAudit)
    .mockResolvedValueOnce({ session_id: 'b', count: 1, entries: [base] })
    .mockResolvedValueOnce({ session_id: 'a', count: 1, entries: [{ ...base, status: 'blocked', hitl_triggered: true, hitl_decision: 'user_denied', params: '[REDACTED]' }] })
  render(<AuditPage />)
  await screen.findByRole('alert')
  expect(screen.queryAllByText('shell_exec')).toHaveLength(0)
  fireEvent.click(screen.getByRole('button', { name: /刷新/ }))
  expect(await screen.findByText('用户拒绝')).toBeInTheDocument()
  expect(screen.queryByText('[REDACTED]')).not.toBeInTheDocument()
})

it('labels the gate that rejected a call without claiming a schema failure', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    session_id: 'a', count: 1,
    entries: [{ ...base, error: 'timed out after 1s', status: 'error', gate: 'timeout', schema_validation: 'passed' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('timeout')).toBeInTheDocument())
  expect(screen.queryByText('schema fail')).not.toBeInTheDocument()
})

it('still flags real schema failures', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    session_id: 'a', count: 1,
    entries: [{ ...base, error: "'path' is a required property", status: 'error', gate: 'schema', schema_validation: 'failed' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('schema fail')).toBeInTheDocument())
  expect(screen.getByText('schema')).toBeInTheDocument()
})

it('renders the recorded result summary', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    session_id: 'a', count: 1,
    entries: [{ ...base, status: 'ok', gate: '', schema_validation: 'passed', result_summary: '{"status":"ok"}' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('{"status":"ok"}')).toBeInTheDocument())
  expect(screen.queryByText('(none)')).not.toBeInTheDocument()
})
