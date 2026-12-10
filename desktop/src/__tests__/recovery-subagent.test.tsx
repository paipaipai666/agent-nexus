import { afterEach, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { api } from '../services/api'
import { useCollaborationStore } from '../services/collaborationStore'
import { parseCommunication } from '../services/subagentWorkspace'
import SubagentPage from '../pages/SubagentPage'

afterEach(() => { cleanup(); useCollaborationStore.setState({ sessions: {} }); vi.restoreAllMocks() })

it('shows a trajectory failure and retries the same subagent', async () => {
  Element.prototype.scrollIntoView = vi.fn()
  vi.spyOn(api, 'restoreSession').mockResolvedValue({ session_id: 's', restored: true })
  vi.spyOn(api, 'getSubagents').mockResolvedValue({ session_id: 's', subagents: [] })
  const events = vi.spyOn(api, 'getSessionEvents').mockRejectedValue(new Error('offline'))
  render(<MemoryRouter initialEntries={['/chat/s/subagent/a']}><Routes><Route path="/chat/:sessionId/subagent/:subagentId" element={<SubagentPage />} /></Routes></MemoryRouter>)
  await screen.findByText(/子任务过程加载失败/)
  expect(screen.queryByText(/未找到该子代理/)).not.toBeInTheDocument()
  events.mockResolvedValue({ session_id: 's', events: [], last_id: 0, count: 0 })
  await userEvent.click(screen.getByRole('button', { name: '重试子任务过程' }))
  await screen.findByText(/未找到该子代理/)
  expect(events.mock.calls.at(-1)).toEqual(['s', 0, 'a', 'trajectory'])
})

it('focuses the linked question and preserves the reply draft when it expires', async () => {
  const question = {
    id: 7, session_id: 's', run_id: 'r', request_id: 'ask-7', subagent_id: 'a', child_run_id: 'attempt-a',
    sender: 'a', recipient: 'parent', kind: 'question', content: '读哪个测试文件？', delivery: 'applied',
    step_id: 1, question_state: 'open', reason: '', revision: 1, ts: 2,
  }
  vi.spyOn(api, 'restoreSession').mockResolvedValue({ session_id: 's', restored: true })
  vi.spyOn(api, 'getSubagents').mockResolvedValue({
    session_id: 's', collaboration_enabled: true, subagents: [{
      subagent_id: 'a', name: '文件检查', role: 'explorer', task: '检查文件', status: 'waiting', current_tool: '',
      started_at: 1, finished_at: null, steps_used: 1, error: '', run_id: 'r', child_run_id: 'attempt-a', collaborative: true,
    }],
  })
  vi.spyOn(api, 'getSessionEvents').mockResolvedValue({ session_id: 's', events: [], last_id: 0, count: 0 })
  vi.spyOn(api, 'getSubagentMessages').mockResolvedValue({ messages: [parseCommunication(question)], last_id: 7, count: 1 })
  const send = vi.spyOn(api, 'sendSubagentMessage').mockResolvedValue(parseCommunication({
    ...question, id: 8, kind: 'instruction', sender: 'user', recipient: 'a', question_state: '', delivery: 'queued',
  }))

  const renderQuestionLink = () => render(<MemoryRouter initialEntries={['/chat/s/subagent/a?question=7']}><Routes><Route path="/chat/:sessionId/subagent/:subagentId" element={<SubagentPage />} /></Routes></MemoryRouter>)
  renderQuestionLink()
  await screen.findByText('答复问题 #7')
  const composer = screen.getByRole('textbox', { name: '补充要求或答复' })
  expect(composer).toHaveFocus()
  await userEvent.type(composer, '先读取测试文件')

  act(() => useCollaborationStore.getState().receive('s', 'a', [parseCommunication({ ...question, revision: 2, question_state: 'expired' })]))
  expect(await screen.findByRole('alert')).toHaveTextContent('该问题已关闭或无法答复')
  expect(composer).toHaveValue('先读取测试文件')
  expect(screen.getByRole('button', { name: '发送' })).toBeDisabled()
  expect(send).not.toHaveBeenCalled()

  await userEvent.click(screen.getByRole('button', { name: '改为追加指令' }))
  await userEvent.click(screen.getByRole('button', { name: '发送' }))
  await waitFor(() => expect(send).toHaveBeenCalledOnce())
  expect(send.mock.calls[0][2]).not.toHaveProperty('question_id')

  cleanup()
  renderQuestionLink()
  expect(await screen.findByText('链接中的问题已关闭或无法答复。')).toBeInTheDocument()
  expect(screen.queryByText('答复问题 #7')).not.toBeInTheDocument()
})
