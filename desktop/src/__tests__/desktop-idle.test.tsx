import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'

const session = vi.hoisted(() => ({
  sessions: new Map(), isSessionRunning: () => false,
  sessionId: 'test', connectionState: 'disconnected',
}))

vi.mock('../components/session/SessionProvider', () => ({ useSession: () => session }))
vi.mock('../services/api', () => ({
  api: { getRecentSessions: async () => ({ sessions: [] }) },
}))

afterEach(() => {
  cleanup()
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

function selectBuild(mode: string) {
  vi.resetModules()
  vi.stubEnv('MODE', mode === 'mygo' ? 'mygo' : 'production')
  vi.stubEnv('ELECTRON', mode === 'production' ? '1' : undefined)
}

async function newChat(mode: string) {
  selectBuild(mode)
  const { default: Sidebar } = await import('../components/layout/Sidebar')
  render(<MemoryRouter><Sidebar /></MemoryRouter>)
  const button = await screen.findByRole('button', { name: '新建聊天' })
  const beam = button.closest('[data-beam]')
  if (!beam) throw new Error('Missing new chat border')
  return { button, beam }
}

function finish(beam: Element, phase: string) {
  const type = 'AnimationEvent' in window ? 'animationend' : 'webkitAnimationEnd'
  const event = new Event(type, { bubbles: true })
  Object.defineProperty(event, 'animationName', { value: `beam-fade-${phase}-${beam.getAttribute('data-beam')}` })
  fireEvent(beam, event)
}

describe('Desktop idle animations', () => {
  it.each(['production', 'mygo'])('settles the %s new chat border after entrance, pointer entry and keyboard focus', async mode => {
    const { button, beam } = await newChat(mode)
    function settle() {
      expect(beam).toHaveAttribute('data-active')
      finish(beam, 'in')
      expect(beam).toHaveAttribute('data-fading')
      finish(beam, 'out')
      expect(beam).not.toHaveAttribute('data-active')
      expect(beam).not.toHaveAttribute('data-fading')
    }
    settle()
    fireEvent.pointerEnter(button)
    settle()
    fireEvent.focus(button)
    settle()
  })

  it.each(['production', 'mygo'])('does not activate the %s border when motion is reduced', async mode => {
    const media = window.matchMedia('(prefers-reduced-motion: reduce)')
    vi.stubGlobal('matchMedia', (query: string) => ({ ...media, matches: query.includes('reduced-motion') }))
    const { button, beam } = await newChat(mode)
    fireEvent.pointerEnter(button)
    fireEvent.focus(button)
    expect(beam).not.toHaveAttribute('data-active')
  })

  it('keeps the standalone browser comparison independent of Electron settings', async () => {
    const { beam } = await newChat('browser')
    finish(beam, 'in')
    expect(beam).toHaveAttribute('data-active')
  })

  it.each([
    ['mygo', 'connected', '已连接', false],
    ['mygo', 'disconnected', '未连接', false],
    ['mygo', 'connecting', '正在连接', true],
    ['production', 'connected', '已连接', false],
    ['production', 'disconnected', '未连接', false],
    ['production', 'connecting', '正在连接', true],
  ] as const)('shows %s %s status without unnecessary pulses', async (mode, state, label, animated) => {
    selectBuild(mode)
    const { default: StatusBar } = await import('../components/layout/StatusBar')
    session.connectionState = state
    render(<StatusBar />)
    const dot = screen.getByText(label).querySelector('span')
    expect(dot).toBeInTheDocument()
    expect(dot?.classList.contains('animate-pulse')).toBe(animated)
  })
})
