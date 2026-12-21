import { describe, expect, it } from 'vitest'
import { parseRecovery } from '../services/recovery'

describe('incomplete run recovery', () => {
  it.each(['partial', 'blocked'])('preserves %s with its reason and answer', status => {
    const input = { session_id: 's', run_id: 'r', question: '核查市场', answer: '未核实', reason: '未取得来源', persisted: true, status }
    expect(parseRecovery(input)).toMatchObject({ ...input, execution_active: false })
  })
})
