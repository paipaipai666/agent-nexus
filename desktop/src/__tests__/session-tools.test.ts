import { expect, it } from 'vitest'
import { createEmptySession } from '../components/session/sessionState'
import { startTool, finishTool, settleTools } from '../components/session/sessionTools'

it('keeps unfinished calls from other runs intact when a turn ends', () => {
  const call = { tool_name: 'file_list', tool_call_id: 'shared' }
  const first = startTool(createEmptySession('s'), { ...call, run_id: 'one' }, 'card-1', new Date())
  const second = startTool(first, { ...call, run_id: 'two' }, 'card-2', new Date())
  const closed = settleTools(second.messages, 'two', 'error')
  expect(closed.map(m => m.toolStatus)).toEqual(['running', 'error'])
  expect(second.messages[1].toolStatus).toBe('running')
  const late = finishTool({ ...second, messages: closed }, { ...call, run_id: 'two', result: 'replayed' })
  expect(late.messages.map(m => m.content)).toEqual(['', 'replayed'])
  expect(finishTool(late, { ...call, run_id: 'two', result: 'duplicate' })).toBe(late)
})
