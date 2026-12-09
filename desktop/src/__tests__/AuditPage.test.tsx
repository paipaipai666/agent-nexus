import { beforeEach, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { api } from '../services/api'
import AuditPage from '../pages/AuditPage'

vi.mock('../services/api', () => ({ api: { getAudit: vi.fn() } }))

const base = {
  tool_name: 'shell_exec', caller: 'react_agent', params: '{}', result_summary: '',
  duration_ms: 12, hitl_triggered: false, error: null, timestamp: 1,
}

beforeEach(() => {
  vi.resetAllMocks()
})

it('labels the gate that rejected a call without claiming a schema failure', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    entries: [{ ...base, error: 'timed out after 1s', status: 'error', gate: 'timeout', schema_validation: 'passed' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('timeout')).toBeInTheDocument())
  expect(screen.queryByText('schema fail')).not.toBeInTheDocument()
})

it('still flags real schema failures', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    entries: [{ ...base, error: "'path' is a required property", status: 'error', gate: 'schema', schema_validation: 'failed' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('schema fail')).toBeInTheDocument())
  expect(screen.getByText('schema')).toBeInTheDocument()
})

it('renders the recorded result summary', async () => {
  vi.mocked(api.getAudit).mockResolvedValue({
    entries: [{ ...base, status: 'ok', gate: '', schema_validation: 'passed', result_summary: '{"status":"ok"}' }],
  })
  render(<AuditPage />)
  await waitFor(() => expect(screen.getByText('{"status":"ok"}')).toBeInTheDocument())
  expect(screen.queryByText('(none)')).not.toBeInTheDocument()
})
