import { Minus, Square, X, Sun, Moon, Search, PanelLeft, PanelLeftClose } from 'lucide-react'
import { useLocation } from 'react-router-dom'
import { useTheme } from '../theme/ThemeProvider'
import { useUIStore } from '../../services/ui'
import { navItemForPath, settingsItemForPath } from '../layout/nav'

export default function Titlebar() {
  const { theme, toggleTheme } = useTheme()
  const location = useLocation()
  const setPaletteOpen = useUIStore((s) => s.setPaletteOpen)
  const sidebarCollapsed = useUIStore((s) => s.sidebarCollapsed)
  const toggleSidebar = useUIStore((s) => s.toggleSidebar)
  const current = navItemForPath(location.pathname)

  return (
    <div
      className="h-11 flex items-center select-none shrink-0 relative z-10"
      style={{
        background: 'color-mix(in srgb, var(--surface-0) 80%, transparent)',
        backdropFilter: 'blur(16px) saturate(1.4)',
        WebkitBackdropFilter: 'blur(16px) saturate(1.4)',
        borderBottom: '1px solid var(--border-subtle)',
        WebkitAppRegion: 'drag',
      } as React.CSSProperties}
    >
      {}
      <div className="w-14 sm:w-[232px] shrink-0 px-3 flex items-center gap-2">
        <button
          type="button"
          onClick={toggleSidebar}
          className="window-no-drag w-8 h-8 grid place-items-center rounded-md transition-colors hover:bg-[var(--surface-3)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
          style={{ color: 'var(--fg-secondary)' }}
          aria-label={sidebarCollapsed ? '显示侧栏' : '隐藏侧栏'}
          aria-expanded={!sidebarCollapsed}
          aria-controls="navigation-sidebar"
          title={`${sidebarCollapsed ? '显示' : '隐藏'}侧栏（Ctrl+B）`}
        >
          {sidebarCollapsed ? <PanelLeft size={17} /> : <PanelLeftClose size={17} />}
        </button>
      </div>

      {}
      <div
        className="absolute left-1/2 -translate-x-1/2 hidden lg:flex items-center gap-1.5 text-[13px]"
        style={{ color: 'var(--fg-muted)' }}
      >
        <span>{current?.label ?? '聊天'}</span>
        {(() => {
          const sub = settingsItemForPath(location.pathname)
          return sub && sub.path !== '/settings' ? (
            <>
              <span style={{ color: 'var(--fg-faint)' }}>/</span>
              <span style={{ color: 'var(--fg-secondary)' }}>{sub.label}</span>
            </>
          ) : null
        })()}
        {location.pathname.startsWith('/chat/') && (
          <>
            <span style={{ color: 'var(--fg-faint)' }}>/</span>
            <span className="font-mono text-[12px]" style={{ color: 'var(--fg-secondary)' }}>
              {location.pathname.split('/').pop()?.slice(0, 8)}
            </span>
          </>
        )}
      </div>

      {}
      <div className="flex items-center h-full ml-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
        <button
          onClick={() => setPaletteOpen(true)}
          aria-label="搜索"
          className="flex items-center gap-2 h-[30px] px-2.5 mr-2 rounded-full transition-colors font-mono text-[13px] sm:min-w-[190px]"
          style={{
            background: 'var(--surface-2)',
            border: '1px solid var(--border-subtle)',
            color: 'var(--fg-muted)',
          }}
          onMouseEnter={e => { e.currentTarget.style.borderColor = 'var(--border-strong)'; e.currentTarget.style.color = 'var(--fg-secondary)' }}
          onMouseLeave={e => { e.currentTarget.style.borderColor = 'var(--border-subtle)'; e.currentTarget.style.color = 'var(--fg-muted)' }}
        >
          <Search size={13} />
          <span className="hidden sm:inline">搜索</span>
          <span className="ml-auto hidden sm:inline" style={{ color: 'var(--fg-faint)' }}>Ctrl K</span>
        </button>
        <button
          onClick={toggleTheme}
          className="w-10 h-full grid place-items-center transition-colors"
          style={{ color: 'var(--fg-muted)' }}
          onMouseEnter={e => { e.currentTarget.style.background = 'var(--surface-3)'; e.currentTarget.style.color = 'var(--fg)' }}
          onMouseLeave={e => { e.currentTarget.style.background = 'transparent'; e.currentTarget.style.color = 'var(--fg-muted)' }}
          title={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}
          aria-label={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}
        >
          {theme === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
        </button>
        <button
          onClick={() => window.electronAPI?.minimize()}
          aria-label="最小化窗口"
          title="最小化窗口"
          className="w-10 h-full grid place-items-center transition-colors"
          style={{ color: 'var(--fg-muted)' }}
          onMouseEnter={e => { e.currentTarget.style.background = 'var(--surface-3)'; e.currentTarget.style.color = 'var(--fg)' }}
          onMouseLeave={e => { e.currentTarget.style.background = 'transparent'; e.currentTarget.style.color = 'var(--fg-muted)' }}
        >
          <Minus size={14} />
        </button>
        <button
          onClick={() => window.electronAPI?.maximize()}
          aria-label="最大化或还原窗口"
          title="最大化或还原窗口"
          className="w-10 h-full grid place-items-center transition-colors"
          style={{ color: 'var(--fg-muted)' }}
          onMouseEnter={e => { e.currentTarget.style.background = 'var(--surface-3)'; e.currentTarget.style.color = 'var(--fg)' }}
          onMouseLeave={e => { e.currentTarget.style.background = 'transparent'; e.currentTarget.style.color = 'var(--fg-muted)' }}
        >
          <Square size={12} />
        </button>
        <button
          onClick={() => window.electronAPI?.close()}
          aria-label="关闭窗口"
          title="关闭窗口"
          className="w-10 h-full grid place-items-center transition-colors"
          style={{ color: 'var(--fg-muted)' }}
          onMouseEnter={e => { e.currentTarget.style.background = 'var(--red)'; e.currentTarget.style.color = 'white' }}
          onMouseLeave={e => { e.currentTarget.style.background = 'transparent'; e.currentTarget.style.color = 'var(--fg-muted)' }}
        >
          <X size={14} />
        </button>
      </div>
    </div>
  )
}
