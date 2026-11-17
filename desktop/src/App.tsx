import { useState, useCallback, useEffect } from 'react'
import { BrowserRouter, HashRouter, Routes, Route } from 'react-router-dom'
import AppShell from './components/layout/AppShell'
import ThemeProvider from './components/theme/ThemeProvider'
import SessionProvider from './components/session/SessionProvider'

import LoadingScreen from './components/LoadingScreen'
import type { BackendStatus } from './services/backend'
import ChatPage from './pages/ChatPage'
import KnowledgePage from './pages/KnowledgePage'
import SkillsPage from './pages/SkillsPage'
import MCPPage from './pages/MCPPage'
import MemoryPage from './pages/MemoryPage'
import PluginsPage from './pages/PluginsPage'
import SettingsPage from './pages/SettingsPage'
import StatsPage from './pages/StatsPage'
import HealthPage from './pages/HealthPage'
import AlertsPage from './pages/AlertsPage'
import AuditPage from './pages/AuditPage'
import EvalPage from './pages/EvalPage'
import TimelinePage from './pages/TimelinePage'
import SubagentPage from './pages/SubagentPage'
import WikiPage from './pages/WikiPage'

const DEFAULT_BACKEND_PORT = 18765

const Router = window.electronAPI ? HashRouter : BrowserRouter

export default function App() {
  const [backendStatus, setBackendStatus] = useState<BackendStatus | null>(null)
  const [backendPort, setBackendPort] = useState(DEFAULT_BACKEND_PORT)

  useEffect(() => {
    window.electronAPI?.getBackendStatus().then((status) => {
      if (status.port) setBackendPort(status.port)
    })
  }, [])

  const handleReady = useCallback((status: BackendStatus) => {
    setBackendStatus(status)
  }, [])

  if (backendStatus === null) {
    return (
      <ThemeProvider>
        <LoadingScreen onReady={handleReady} backendPort={backendPort} />
      </ThemeProvider>
    )
  }

  return (
    <ThemeProvider>
      <SessionProvider>
        <Router>
          <AppShell>
          <Routes>
            <Route path="/" element={<ChatPage />} />
            <Route path="/chat/:sessionId/timeline" element={<TimelinePage />} />
            <Route path="/chat/:sessionId/subagent/:subagentId" element={<SubagentPage />} />
            <Route path="/chat/:sessionId/subagent/:subagentId/timeline" element={<TimelinePage />} />
            <Route path="/chat/:sessionId" element={<ChatPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="/settings/knowledge" element={<KnowledgePage />} />
            <Route path="/settings/wiki" element={<WikiPage />} />
            <Route path="/settings/skills" element={<SkillsPage />} />
            <Route path="/settings/mcp" element={<MCPPage />} />
            <Route path="/settings/memory" element={<MemoryPage />} />
            <Route path="/settings/plugins" element={<PluginsPage />} />
            <Route path="/settings/stats" element={<StatsPage />} />
            <Route path="/settings/health" element={<HealthPage />} />
            <Route path="/settings/alerts" element={<AlertsPage />} />
            <Route path="/settings/audit" element={<AuditPage />} />
            <Route path="/settings/eval" element={<EvalPage />} />
          </Routes>
          </AppShell>
        </Router>
      </SessionProvider>
    </ThemeProvider>
  )
}
