import { useEffect, useRef, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import Sidebar from './Sidebar'
import SettingsNav, { type ChatLocation } from './SettingsNav'
import PendingWork from './PendingWork'
import StatusBar from './StatusBar'
import Titlebar from '../titlebar/Titlebar'
import CommandPalette from '../palette/CommandPalette'
import BackendRecoveryBanner from '../BackendRecoveryBanner'
import { useUIStore } from '../../services/ui'

interface AppShellProps {
  children: ReactNode
}

export default function AppShell({ children }: AppShellProps) {
  const location = useLocation()
  const { pathname, search, hash } = location
  const lastChatLocation = useRef<ChatLocation | null>(null)
  const sidebarCollapsed = useUIStore((s) => s.sidebarCollapsed)
  const isChat = pathname === '/' || pathname.startsWith('/chat/')
  const isSettings = pathname === '/settings' || pathname.startsWith('/settings/')
  const showSidebar = (isChat || isSettings) && !sidebarCollapsed

  useEffect(() => {
    const compact = window.matchMedia('(max-width: 639px)')
    const resize = () => useUIStore.setState({
      sidebarCollapsed: compact.matches || localStorage.getItem('agentnexus-sidebar') === 'collapsed',
    })
    resize()
    compact.addEventListener('change', resize)
    return () => compact.removeEventListener('change', resize)
  }, [])

  useEffect(() => {
    if (isChat) lastChatLocation.current = { pathname, search, hash }
  }, [isChat, pathname, search, hash])

  return (
    <div className="flex flex-col h-screen" style={{ background: 'var(--surface-0)' }}>
      <Titlebar />
      <BackendRecoveryBanner />
      <PendingWork />
      <div className="relative flex flex-1 overflow-hidden">
        <div
          id="navigation-sidebar"
          aria-hidden={!showSidebar}
          inert={!showSidebar}
          className="shrink-0 overflow-hidden max-sm:absolute max-sm:inset-y-0 max-sm:left-0 max-sm:z-30 sm:motion-safe:transition-[width]"
          style={{
            width: showSidebar ? 232 : 0,
            background: 'var(--surface-1)',
            borderRight: showSidebar ? '1px solid var(--border-subtle)' : 'none',
          }}
        >
          {isChat && <Sidebar />}
          {isSettings && <SettingsNav returnTo={lastChatLocation.current} />}
        </div>
        {showSidebar && <button type="button" aria-label="收起导航" onClick={useUIStore.getState().toggleSidebar} className="absolute inset-0 z-[25] bg-black/30 sm:hidden" />}
        <main className="flex-1 flex flex-col overflow-hidden">
          {children}
        </main>
      </div>
      <StatusBar />
      <CommandPalette />
    </div>
  )
}
