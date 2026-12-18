import { useState } from 'react'
import { FileText, Search, Shield, Clock, AlertTriangle, RefreshCw } from 'lucide-react'
import { api, type AuditEntry } from '../services/api'
import { useApiQuery } from '../hooks/useApiQuery'
import { useSession } from '../components/session/SessionProvider'

const decisions: Record<string, string> = {
  user_allowed: '用户批准', user_denied: '用户拒绝', no_channel: '无确认通道', cancelled: '审批取消', timeout: '审批超时',
}

function outcome(entry: AuditEntry) {
  if (entry.gate === 'cancelled') return '已取消'
  if (entry.status === 'blocked') return '已拦截'
  if (entry.status === 'error' || entry.error) return '失败'
  return entry.status === 'ok' ? '成功' : '未标记'
}

const riskColors: Record<string, string> = {
  low: 'var(--fg-faint)',
  medium: 'var(--amber)',
  high: 'var(--red)',
}

export default function AuditPage() {
  const { sessionId } = useSession()
  if (!sessionId) return <p className="px-6 py-4 text-sm" style={{ color: 'var(--fg-muted)' }}>请先选择会话，再查看操作审计。</p>
  return <SessionAudit key={sessionId} sessionId={sessionId} />
}

function SessionAudit({ sessionId }: { sessionId: string }) {
  const [limit, setLimit] = useState(50)
  const [toolFilter, setToolFilter] = useState('')
  const [searchQuery, setSearchQuery] = useState('')
  const { data, loading, error, reload } = useApiQuery(async signal => {
    const page = await api.getAudit(sessionId, limit, toolFilter || undefined, signal)
    if (page.session_id !== sessionId) throw new Error('审计响应与当前会话不匹配')
    return page.entries
  }, [sessionId, limit, toolFilter])
  const entries = error || loading ? [] : data ?? []
  const q = searchQuery.trim().toLowerCase()
  const filtered = entries.filter(e => !q || [e.tool_name, e.caller, e.gate, e.risk_level, outcome(e), decisions[e.hitl_decision ?? '']]
    .some(value => value?.toLowerCase().includes(q)))

  const formatTime = (ts: number) => {
    const d = new Date(ts * 1000)
    return d.toLocaleString()
  }

  const uniqueTools = [...new Set([toolFilter, ...entries.map(e => e.tool_name)].filter(Boolean))].sort()

  return (
    <div className="flex-1 flex flex-col overflow-hidden">
      <div className="px-6 py-4 flex flex-wrap gap-3 items-center justify-between" style={{ borderBottom: '1px solid var(--border)' }}>
        <div>
          <h1 className="text-lg font-semibold" style={{ color: 'var(--fg)' }}>操作审计</h1>
          <p className="text-xs mt-0.5" style={{ color: 'var(--fg-muted)' }}>当前会话与子代理共保留最近 256 条记录，后端重启后清空。</p>
        </div>
        <div className="flex items-center gap-2">
          <div className="relative">
            <Search size={12} className="absolute left-2 top-1/2 -translate-y-1/2" style={{ color: 'var(--fg-faint)' }} />
            <input
              type="text"
              placeholder="搜索工具、调用者或状态"
              aria-label="搜索审计记录"
              value={searchQuery}
              onChange={e => setSearchQuery(e.target.value)}
              className="input-field text-xs pl-7 w-40"
            />
          </div>
          <select aria-label="工具" value={toolFilter} onChange={e => setToolFilter(e.target.value)} className="input-field text-xs">
            <option value="">所有工具</option>
            {uniqueTools.map(t => <option key={t} value={t}>{t}</option>)}
          </select>
          <select aria-label="记录条数" value={limit} onChange={e => setLimit(Number(e.target.value))} className="input-field text-xs">
            <option value={20}>20</option>
            <option value={50}>50</option>
            <option value={100}>100</option>
          </select>
          <button type="button" className="input-field inline-flex items-center gap-1.5 text-xs" onClick={reload} disabled={loading}>
            <RefreshCw size={13} />刷新
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto px-6 py-4 space-y-4">
        <div className="grid grid-cols-4 gap-3">
          {[
            { label: '当前记录', value: entries.length, icon: FileText, color: 'var(--accent)' },
            { label: '失败或拦截', value: entries.filter(e => e.error || e.status === 'blocked' || e.status === 'error').length, icon: AlertTriangle, color: 'var(--red)' },
            { label: '人工确认', value: entries.filter(e => e.hitl_triggered).length, icon: Shield, color: 'var(--amber)' },
            { label: '平均耗时', value: entries.length ? `${Math.round(entries.reduce((s, e) => s + e.duration_ms, 0) / entries.length)}ms` : '-', icon: Clock, color: 'var(--cyan)' },
          ].map(({ label, value, icon: Icon, color }) => (
            <div key={label} className="p-3 rounded-lg" style={{ background: 'var(--surface-2)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-card), var(--card-highlight)' }}>
              <div className="flex items-center gap-2 mb-1">
                <Icon size={12} style={{ color }} />
                <span className="text-xs" style={{ color: 'var(--fg-muted)' }}>{label}</span>
              </div>
              <p className="text-lg font-semibold" style={{ color: 'var(--fg)' }}>{value}</p>
            </div>
          ))}
        </div>

        {loading ? (
          <div className="flex items-center justify-center py-12">
            <div className="w-5 h-5 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: 'var(--fg-faint)', borderTopColor: 'transparent' }} />
          </div>
        ) : error ? (
          <p role="alert" className="text-sm" style={{ color: 'var(--red)' }}>无法读取当前会话的审计记录。请刷新重试。</p>
        ) : filtered.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-12 gap-3">
            <FileText size={32} style={{ color: 'var(--fg-faint)' }} />
            <p className="text-sm" style={{ color: 'var(--fg-muted)' }}>{q || toolFilter ? '没有匹配的审计记录' : '当前会话暂无审计记录'}</p>
          </div>
        ) : (
          <div className="space-y-1.5">
            {filtered.map((entry, i) => {
              const isError = !!entry.error || entry.status === 'error'
              const summary = entry.result_summary !== '[REDACTED]' && entry.result_summary
              const riskColor = riskColors[entry.risk_level || 'low'] || 'var(--fg-faint)'
              return (
                <div
                  key={i}
                  className="px-3.5 py-3 rounded-lg"
                  style={{ background: isError ? 'var(--red-muted)' : entry.hitl_triggered ? 'var(--amber-muted)' : 'var(--surface-1)', border: '1px solid var(--border)' }}
                >
                  <div className="flex flex-wrap items-center gap-2 text-xs">
                    <span className="text-xs font-mono font-medium px-1.5 py-0.5 rounded" style={{ background: 'var(--surface-3)', color: 'var(--accent)' }}>
                      {entry.tool_name}
                    </span>
                    <span className="text-xs" style={{ color: 'var(--fg-faint)' }}>by {entry.caller}</span>
                    {entry.risk_level && entry.risk_level !== 'low' && (
                      <span className="text-xs px-1.5 py-0.5 rounded" style={{ background: 'var(--surface-3)', color: riskColor }}>
                        {entry.risk_level}
                      </span>
                    )}
                    <span>{outcome(entry)}</span>
                    {entry.hitl_triggered && (
                      <span className="text-xs px-1.5 py-0.5 rounded" style={{ background: 'var(--amber-muted)', color: 'var(--amber)' }}>{decisions[entry.hitl_decision ?? ''] ?? '人工确认'}</span>
                    )}
                    {entry.gate && (
                      <span className="text-xs px-1.5 py-0.5 rounded" style={{ background: 'var(--surface-3)', color: 'var(--fg-muted)' }}>{entry.gate}</span>
                    )}
                    {entry.schema_validation === 'failed' && (
                      <span className="text-xs px-1.5 py-0.5 rounded" style={{ background: 'var(--red-muted)', color: 'var(--red)' }}>schema fail</span>
                    )}
                    <span className="text-xs ml-auto font-mono" style={{ color: 'var(--fg-faint)' }}>
                      {entry.duration_ms.toFixed(0)}ms
                    </span>
                    <span className="text-xs" style={{ color: 'var(--fg-faint)' }}>{formatTime(entry.timestamp)}</span>
                  </div>

                  {summary && <p className="mt-1.5 text-xs font-mono break-all">{summary}</p>}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
