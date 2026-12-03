import { describe, expect, it } from 'vitest'
import { unwrapStreamingAnswer } from '../utils/unwrapAnswer'
import { transformHistoryMessages } from '../utils/historyTransform'
import { parseDiffLines } from '../utils/toolDisplay'

function random(seed: number) {
  let state = seed >>> 0
  return () => {
    state = (state * 1664525 + 1013904223) >>> 0
    return state / 0x100000000
  }
}

function randomText(seed: number, max = 40) {
  const next = random(seed)
  const alphabet = 'abcXYZ 你好\\n\\t"{}[]:-+@#'
  const length = Math.floor(next() * max)
  let text = ''
  for (let index = 0; index < length; index += 1) {
    text += alphabet[Math.floor(next() * alphabet.length)]
  }
  return text
}

describe('property invariants from fixed UI bugs', () => {
  it('unwraps every complete answer object without losing its text', () => {
    for (let seed = 1; seed <= 300; seed += 1) {
      const answer = randomText(seed, 80)
      const raw = JSON.stringify({ answer })
      expect(unwrapStreamingAnswer(raw)).toBe(answer)
    }
  })

  it('never throws on truncated streaming JSON', () => {
    for (let seed = 1; seed <= 300; seed += 1) {
      const value = randomText(seed, 80)
      const raw = `{"answer":"${value.replace(/["\\]/g, '')}`
      expect(() => unwrapStreamingAnswer(raw)).not.toThrow()
    }
  })

  it('history ids stay unique and visible messages keep their order', () => {
    for (let seed = 1; seed <= 100; seed += 1) {
      const next = random(seed)
      const roles = ['user', 'assistant', 'tool', 'system']
      const stm = Array.from({ length: 12 }, (_, index) => ({
        role: roles[Math.floor(next() * roles.length)],
        content: `${index}:${randomText(seed + index, 30)}`,
        ts: index,
      }))
      const messages = transformHistoryMessages(stm)
      const ids = messages.map(message => message.id)
      expect(new Set(ids).size).toBe(ids.length)
      const sourceOrder = messages
        .map(message => Number.parseInt(message.content.split(':')[0], 10))
        .filter(Number.isFinite)
      expect(sourceOrder).toEqual([...sourceOrder].sort((a, b) => a - b))
    }
  })

  it('diff parsing preserves every input line when it recognizes a diff', () => {
    for (let seed = 1; seed <= 100; seed += 1) {
      const body = Array.from({ length: 20 }, (_, index) => {
        const prefix = index % 4 === 0 ? '@@ ' : index % 4 === 1 ? '+' : index % 4 === 2 ? '-' : ' '
        return prefix + randomText(seed + index, 20)
      }).join('\n')
      const parsed = parseDiffLines(body)
      expect(parsed).not.toBeNull()
      expect(parsed!.map(line => line.text).join('\n')).toBe(body)
      expect(parsed!.length).toBe(body.split('\n').length)
    }
  })
})
