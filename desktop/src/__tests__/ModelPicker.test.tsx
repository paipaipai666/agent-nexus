import { beforeEach, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { api } from '../services/api'
import type { ModelCapabilities } from '../services/modelCapabilities'
import ModelPicker from '../components/chat/ModelPicker'

vi.mock('thinking-orbs', () => ({ ThinkingOrb: () => null }))
vi.mock('../services/api', () => ({ api: {
  getLlmProviders: vi.fn(), getModelCapabilities: vi.fn(),
} }))

const unknown: ModelCapabilities = {
  model: 'fixture', base_url: 'http://localhost/v1', source: 'unknown',
  tool_calling: false, json_mode: false, json_schema: false, thinking: false, vision: false,
  parallel_tool_calls: false, max_context_tokens: 0, max_output_tokens: 32768, session_disabled: [],
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.getLlmProviders).mockResolvedValue({ providers: [], active: '', active_model: '', judge_model: '', legacy: { model_id: '', base_url: '', has_api_key: false } })
  vi.mocked(api.getModelCapabilities).mockResolvedValue(unknown)
})

it('marks unconfigured capabilities as assumptions instead of unsupported', async () => {
  const user = userEvent.setup()
  render(<MemoryRouter><ModelPicker currentModel="fixture" onSwitched={() => {}} /></MemoryRouter>)
  await user.click(screen.getByRole('button', { name: '选择模型' }))
  expect(await screen.findByText('按默认值')).toBeInTheDocument()
  expect(screen.getByLabelText('原生工具：未知')).toBeInTheDocument()
  expect(screen.getByText('上下文 未知 · 输出 33K')).toBeInTheDocument()
})

it('shows configured capabilities as supported', async () => {
  vi.mocked(api.getModelCapabilities).mockResolvedValue({ ...unknown, source: 'config', tool_calling: true, thinking: true })
  const user = userEvent.setup()
  render(<MemoryRouter><ModelPicker currentModel="fixture" onSwitched={() => {}} /></MemoryRouter>)
  await user.click(screen.getByRole('button', { name: '选择模型' }))
  expect(await screen.findByText('配置指定')).toBeInTheDocument()
  expect(screen.getByLabelText('原生工具：支持')).toBeInTheDocument()
  expect(screen.getByLabelText('思考：支持')).toBeInTheDocument()
})

it('offers a reload when the capability request fails', async () => {
  vi.mocked(api.getModelCapabilities).mockRejectedValue(new Error('boom'))
  const user = userEvent.setup()
  render(<MemoryRouter><ModelPicker currentModel="fixture" onSwitched={() => {}} /></MemoryRouter>)
  await user.click(screen.getByRole('button', { name: '选择模型' }))
  expect(await screen.findByText('读取失败')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '重新读取' })).toBeEnabled()
})
