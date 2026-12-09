import { expect, it } from 'vitest'
import { parseModelCapabilities } from '../services/modelCapabilities'

const snapshot = {
  model: 'fixture', base_url: 'http://localhost/v1', source: 'unknown',
  tool_calling: false, json_mode: false, json_schema: false, thinking: false, vision: false,
  parallel_tool_calls: false, max_context_tokens: 0, max_output_tokens: 32768, session_disabled: [],
}

it('keeps unconfirmed capabilities distinguishable from unsupported ones', () => {
  const value = parseModelCapabilities(snapshot)
  expect(value.source).toBe('unknown')
  expect(value.tool_calling).toBe(false)
  expect(value.max_context_tokens).toBe(0)
})

it('accepts configured capabilities', () => {
  const value = parseModelCapabilities({ ...snapshot, source: 'config', tool_calling: true })
  expect(value.source).toBe('config')
  expect(value.tool_calling).toBe(true)
})

it.each([
  { tool_calling: 'false' },
  { source: 'probe' },
  { source: 1 },
  { max_context_tokens: Number.NaN },
  { session_disabled: [false] },
])('rejects malformed remote capability data %j', invalid => {
  expect(() => parseModelCapabilities({ ...snapshot, ...invalid })).toThrow()
})
