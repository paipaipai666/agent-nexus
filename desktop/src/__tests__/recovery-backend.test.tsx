import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { BackendRecovery, waitForBackend } from '../../electron/backendRecovery'
import BackendRecoveryBanner from '../components/BackendRecoveryBanner'

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.useRealTimers() })

it('probes immediately and retries after 75 ms only until the backend is ready', async () => {
  vi.useFakeTimers()
  const healthy = vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true)
  const ready = waitForBackend(() => true, healthy)
  expect(healthy).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(74)
  expect(healthy).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(healthy).toHaveBeenCalledTimes(2)
  await expect(ready).resolves.toBe(true)
  expect(vi.getTimerCount()).toBe(0)
})

it('stops startup probes when the original process exits', async () => {
  vi.useFakeTimers()
  let alive = true
  const healthy = vi.fn().mockResolvedValue(false)
  const ready = waitForBackend(() => alive, healthy)
  await vi.advanceTimersByTimeAsync(1)
  alive = false
  await vi.advanceTimersByTimeAsync(75)
  await expect(ready).resolves.toBe(false)
  expect(healthy).toHaveBeenCalledTimes(1)
})

it('rejects a successful probe from a process replaced while the request was pending', async () => {
  let alive = true
  const ready = waitForBackend(() => alive, async () => true)
  alive = false
  await expect(ready).resolves.toBe(false)
})

it('ends startup polling at the two minute deadline', async () => {
  vi.useFakeTimers()
  const healthy = vi.fn().mockResolvedValue(false)
  const ready = waitForBackend(() => true, healthy)
  await vi.advanceTimersByTimeAsync(120_000)
  await expect(ready).resolves.toBe(false)
  expect(healthy).toHaveBeenCalledTimes(1600)
  expect(vi.getTimerCount()).toBe(0)
})

it('shares concurrent restart attempts and leaves a healthy backend running', async () => {
  let starts = 0
  let stops = 0
  let release: (ready: boolean) => void = () => {}
  const started = new Promise<boolean>(resolve => { release = resolve })
  let healthy = false
  const recovery = new BackendRecovery({ healthy: async () => healthy, stop: async () => { stops++ }, start: async () => { starts++; return started } })
  const first = recovery.recover()
  const second = recovery.recover()
  await Promise.resolve()
  await Promise.resolve()
  release(true)
  expect(await Promise.all([first, second])).toEqual([true, true])
  expect({ starts, stops }).toEqual({ starts: 1, stops: 1 })
  healthy = true
  expect(await recovery.recover()).toBe(true)
  expect({ starts, stops }).toEqual({ starts: 1, stops: 1 })
})

it('restores the backend without replacing the current page or its draft', async () => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 503 })))
  vi.stubGlobal('electronAPI', { getBackendStatus: async () => ({ ready: false, port: 18765 }), restartBackend: async () => ({ ready: true, port: 18765 }), onBackendError: () => () => {} })
  render(<><BackendRecoveryBanner /><textarea aria-label="active draft" defaultValue="keep this work" /></>)
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(screen.getByRole('alert')).toHaveTextContent('当前页面和草稿已保留')
  await act(async () => { screen.getByRole('button', { name: '重启后端' }).click() })
  expect(screen.queryByRole('alert')).toBe(null)
  expect(screen.getByRole('textbox', { name: 'active draft' })).toHaveValue('keep this work')
})
