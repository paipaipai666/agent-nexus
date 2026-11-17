import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { PendingSubmission } from '../services/recovery'

const harness = vi.hoisted(() => ({ navigate: vi.fn(), state: {} as Record<string, unknown> }))

vi.mock('react-router-dom', () => ({ useNavigate: () => harness.navigate }))
vi.mock('../components/session/SessionManager', () => ({ useSession: () => harness.state }))

afterEach(() => cleanup())

function renderWith(pendingSubmission: PendingSubmission) {
  harness.state = {
    sessionId: 's1',
    pendingSubmission,
    recovery: null,
    recoveryNotice: null,
    stopState: 'idle',
    cancelRun: vi.fn(),
    retrySubmission: vi.fn(),
    refreshRecovery: vi.fn(),
    retrySave: vi.fn(),
  }
  return import('../components/chat/RecoveryPanel').then(({ default: RecoveryPanel }) => render(<RecoveryPanel />))
}

const base = { id: 'c1', text: '你好', attachments: [], delivery: 'unsent' as const, phase: 'rejected' as const, message: '尚未配置模型提供商。打开设置添加提供商与密钥，然后重新发送这条消息。' }

it('leaves the explanation to the setup card when the turn never started', async () => {
  await renderWith({ ...base, code: 'provider_not_configured' })

  expect(screen.queryByText(base.message)).toBeNull()
  expect(screen.queryByRole('button', { name: '查询发送状态' })).toBeNull()
  expect(screen.queryByRole('button', { name: '取消待确认请求' })).toBeNull()
  expect(screen.getByRole('button', { name: '重试原提交' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '复制原请求' })).toBeInTheDocument()
  expect(screen.getByText('查看待确认的原请求')).toBeInTheDocument()
})

it('keeps the transport recovery actions for a rejection that is not a configuration gap', async () => {
  await renderWith({ ...base, code: 'submission_conflict', message: '上一个请求还在执行' })

  expect(screen.getByText('上一个请求还在执行')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '查询发送状态' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '取消待确认请求' })).toBeInTheDocument()
})