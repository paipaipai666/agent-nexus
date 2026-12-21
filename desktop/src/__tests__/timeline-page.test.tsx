import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom'
import TimelinePage from '../pages/TimelinePage'
import { api, type TimelineEvent } from '../services/api'

vi.mock('../services/api', () => ({
  api: { getSessionEvents: vi.fn(), getContextSnapshot: vi.fn() },
}))

const events = vi.mocked(api.getSessionEvents)
const snapshots = vi.mocked(api.getContextSnapshot)

function row(id: number, detail: string): TimelineEvent {
  return {
    id, run_id: `run_${id}`, seq: id, ts: 1, step_id: 1,
    event_type: 'tool_start', payload: { name: detail },
  }
}

function page(rows: TimelineEvent[]) {
  return { session_id: 's1', events: rows, last_id: rows[rows.length - 1]?.id ?? 0, count: rows.length }
}

function open(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Link to="/chat/s1/subagent/sub_b/timeline">Open B</Link>
      <Routes>
        <Route path="/chat/:sessionId/timeline" element={<TimelinePage />} />
        <Route path="/chat/:sessionId/subagent/:subagentId/timeline" element={<TimelinePage />} />
        <Route path="/chat/:sessionId/subagent/:subagentId" element={<p>Subagent conversation</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.resetAllMocks()
  events.mockResolvedValue(page([]))
})

afterEach(() => { cleanup(); vi.useRealTimers() })

describe('Agent timelines', () => {
  it('groups stream fragments across pages by run and step, preserving details and raw access', async () => {
    const token = (id: number): TimelineEvent => ({ ...row(id, ''), run_id: 'r', event_type: 'token', payload: { content: '片段' } })
    snapshots.mockRejectedValue(new Error('no snapshot'))
    const rows = Array.from({ length: 40 }, (_, i) => token(i + 1))
    const tail = [{ ...token(41), event_type: 'tool_done', payload: { name: 'web_search', error: true, result: 'offline' } }, { ...token(42), step_id: 2 }]
    events.mockImplementation(async (_sid, after, _agent, view) => {
      if (view === 'raw') return page([...rows, ...tail])
      if (!after) return { ...page(rows), has_more: true }
      return page(tail)
    })
    open('/chat/s1/timeline')
    await screen.findByText('web_search')
    expect(screen.queryAllByText('token')).toHaveLength(0)
    expect(screen.getAllByTestId('timeline-step')).toHaveLength(2)
    expect(screen.getByText('工具失败')).toBeVisible()
    fireEvent.click(screen.getByText('执行详情'))
    fireEvent.click(await screen.findByText('web_search · offline'))
    expect(await screen.findByRole('region', { name: '工具结果' })).toHaveTextContent('offline')
    fireEvent.click(screen.getByText('原始事件'))
    await waitFor(() => expect(screen.getAllByText('token')).toHaveLength(41))
  })

  it('connects skills, individual calls and children to their originating model step', async () => {
    const event = (id: number, event_type: string, payload: Record<string, unknown>): TimelineEvent => ({ ...row(id, ''), run_id: 'r', event_type, payload })
    events.mockResolvedValue(page([
      event(1, 'skill_auto_selected', { skill: 'default/check' }),
      event(2, 'turn_journal', { event: 'LLM_CALL', latency_ms: 240 }),
      event(3, 'tool_start', { name: 'subagent_start', tool_call_id: 'a' }),
      event(4, 'tool_done', { name: 'subagent_start', tool_call_id: 'a', result: '{"subagent_id":"sub_b"}' }),
      event(5, 'tool_done', { name: 'file_read', duration_ms: 18, result: 'returned text' }),
    ]))
    snapshots.mockRejectedValue(new Error('no snapshot'))
    open('/chat/s1/timeline')
    fireEvent.click(await screen.findByRole('button', { name: '调用关系' }))
    const step = within(screen.getByRole('group', { name: '步骤 1 的调用关系' }))
    expect(step.getByRole('button', { name: /default\/check/ })).toBeVisible()
    expect(step.getByRole('link', { name: /sub_b/ })).toHaveAttribute('href', '/chat/s1/subagent/sub_b/timeline')
    expect(step.getAllByRole('button', { name: /subagent_start/ })).toHaveLength(1)
    fireEvent.click(step.getByRole('button', { name: /file_read.*18 ms/ }))
    expect(await screen.findByRole('region', { name: '工具结果' })).toHaveTextContent('returned text')
  })

  it('keeps an answer-only step and flags historical unavailable tools', async () => {
    events.mockResolvedValue(page([
      { ...row(1, ''), event_type: 'tool_done', payload: { name: 'web_fetch', error: false, result: 'Web fetch unavailable: tavily_api_key is not configured.' } },
      { ...row(2, ''), run_id: 'run_1', step_id: 2, event_type: 'token_summary', payload: { chunks: 297, content_chars: 1267 } },
      { ...row(3, ''), run_id: 'run_1', step_id: 0, event_type: 'run_finished', payload: { status: 'blocked', reason: '缺少来源' } },
    ]))
    open('/chat/s1/timeline')
    expect(await screen.findByText('任务受阻')).toBeVisible()
    expect(screen.getByText('工具失败')).toBeVisible()
    expect(screen.getAllByTestId('timeline-step')).toHaveLength(2)
    expect(screen.getByText('生成回复')).toBeVisible()
  })

  it('requests only main agent events on the main timeline', async () => {
    events.mockResolvedValue(page([row(1, 'parent tool')]))
    open('/chat/s1/timeline')
    await screen.findByText('parent tool')
    expect(events).toHaveBeenCalledWith('s1', 0, 'main')
  })

  it('opens a recorded step from a specific run without showing other runs', async () => {
    events.mockResolvedValue(page([row(1, 'unrelated tool'), {
      ...row(2, 'requested tool'), step_id: 0, event_type: 'tool_done',
      payload: { name: 'requested tool', result: { patch: '@@ -1 +1 @@\n-old line\n+new line' } },
    }]))
    open('/chat/s1/timeline?run=run_2&event=2')
    const step = await screen.findByRole('button', { name: /requested tool/ })
    expect(step).toHaveAttribute('aria-pressed', 'true')
    expect(within(await screen.findByRole('region', { name: '工具结果' })).getByText(/\+new line/)).toBeInTheDocument()
    expect(screen.queryByText('unrelated tool')).not.toBeInTheDocument()
    expect(events).toHaveBeenCalledWith('s1', 0, 'main', 'timeline', 'run_2')
  })

  it('loads the child context and returns to its conversation', async () => {
    events.mockResolvedValue(page([row(2, 'child tool')]))
    snapshots.mockResolvedValue({
      session_id: 's1', run_id: 'run_2', step_id: 1, ts: 1,
      message_count: 1, char_count: 12, messages: [{ role: 'user', content: 'Child context' }],
    })
    open('/chat/s1/subagent/sub_a/timeline')
    fireEvent.click(await screen.findByText('child tool'))
    await screen.findByText('Child context')
    expect(events).toHaveBeenCalledWith('s1', 0, 'sub_a')
    expect(snapshots).toHaveBeenCalledWith('s1', 'run_2', 1, 'sub_a')
    fireEvent.click(screen.getByRole('button', { name: '返回子代理' }))
    await screen.findByText('Subagent conversation')
  })

  it('discards an old child request when switching to another child', async () => {
    let resolveA: (value: ReturnType<typeof page>) => void = () => {}
    events.mockImplementation((_sessionId, _after, agentId) => agentId === 'sub_a'
      ? new Promise(resolve => { resolveA = resolve })
      : Promise.resolve(page([row(3, 'B tool')])))
    open('/chat/s1/subagent/sub_a/timeline')
    fireEvent.click(screen.getByText('Open B'))
    await screen.findByText('B tool')
    await act(async () => { resolveA(page([row(2, 'A tool')])) })
    expect(screen.queryByText('A tool')).not.toBeInTheDocument()
    expect(screen.getByText('B tool')).toBeInTheDocument()
    await waitFor(() => expect(events).toHaveBeenCalledWith('s1', 0, 'sub_b'))
  })

  it('appends new child events and reloads from the start', async () => {
    vi.useFakeTimers()
    events.mockResolvedValueOnce(page([row(1, 'first tool')]))
      .mockResolvedValueOnce(page([row(2, 'second tool')]))
      .mockResolvedValueOnce(page([row(1, 'reloaded tool')]))
    open('/chat/s1/subagent/sub_a/timeline')
    await act(async () => {})
    expect(screen.getByText('first tool')).toBeInTheDocument()
    await act(async () => { await vi.advanceTimersByTimeAsync(1500) })
    expect(screen.getByText('second tool')).toBeInTheDocument()
    expect(screen.getAllByText('first tool')).toHaveLength(1)
    fireEvent.click(screen.getByTitle('重新加载'))
    await act(async () => {})
    expect(screen.getByText('reloaded tool')).toBeInTheDocument()
    expect(screen.queryByText('second tool')).not.toBeInTheDocument()
  })

  it('compares measured model time and streamed characters on independent scales', async () => {
    const rows = [1, 2].flatMap(step_id => [
      { ...row(step_id * 2, ''), run_id: 'r', step_id, event_type: 'turn_journal', payload: { event: 'LLM_CALL', latency_ms: step_id === 1 ? 1000 : 3000 } },
      { ...row(step_id * 2 + 1, ''), run_id: 'r', step_id, event_type: 'token_summary', payload: { content_chars: 10, reasoning_chars: 2, chunks: 8 } },
    ])
    events.mockResolvedValue(page(rows))
    open('/chat/s1/timeline')
    const bars = await screen.findAllByTestId('timeline-step')
    expect(bars[1].style.getPropertyValue('--start')).toBe('25%')
    expect(bars[1].style.getPropertyValue('--span')).toBe('75%')
    fireEvent.click(screen.getByRole('button', { name: '输出字符' }))
    expect(bars[1].style.getPropertyValue('--start')).toBe('50%')
    expect(bars[1].style.getPropertyValue('--span')).toBe('50%')
    expect(screen.getByText('24 字符')).toBeVisible()
  })

  it('shows a load failure and recovers on reload', async () => {
    events.mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(page([row(1, 'recovered tool')]))
    open('/chat/s1/subagent/sub_a/timeline')
    await screen.findByRole('alert')
    fireEvent.click(screen.getByTitle('重新加载'))
    await screen.findByText('recovered tool')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
