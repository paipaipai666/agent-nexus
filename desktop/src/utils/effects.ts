import { useEffect, useState } from 'react'
import type { OrbState } from 'thinking-orbs'

export const isDesktopBuild = import.meta.env.MODE === 'mygo' || import.meta.env.ELECTRON === '1'

function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined'
    && typeof window.matchMedia === 'function'
    && window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

export function usePrefersReducedMotion(): boolean {
  const [reduced, setReduced] = useState(prefersReducedMotion)
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const onChange = (e: MediaQueryListEvent) => setReduced(e.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])
  return reduced
}

export function toolOrbState(name: string | undefined | null): OrbState {
  const n = name ?? ''
  if (/search|grep|web_fetch|history_search|snapshot/.test(n)) {
    return 'searching'
  }
  if (/python_execute|shell_exec/.test(n)) {
    return 'solving'
  }
  if (/file_write|memory_save/.test(n)) {
    return 'composing'
  }
  if (n === 'exit_plan_mode') return 'weaving'
  if (/connect|mcp|reload/.test(n)) return 'connecting'
  return 'working'
}
