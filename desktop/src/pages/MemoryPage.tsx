import { useState, useEffect } from 'react'
import { Brain, Trash2, Loader2, Zap, Sparkles } from 'lucide-react'
import { api } from '../services/api'
import { useApiQuery } from '../hooks/useApiQuery'
import { useSession } from '../components/session/SessionProvider'
import PreferencePanel from '../components/PreferencePanel'

const CATEGORY_COLORS: Record<string, { bg: string; text: string; label: string }> = {
  fact: { bg: 'var(--purple-muted)', text: 'var(--purple)', label: 'Fact' },
  preference: { bg: 'var(--blue-muted)', text: 'var(--blue)', label: 'Preference' },
  note: { bg: 'var(--surface-3)', text: 'var(--fg-muted)', label: 'Note' },
  entity_fact: { bg: 'var(--purple-muted)', text: 'var(--purple)', label: 'Fact' },
  conclusion: { bg: 'var(--purple-muted)', text: 'var(--purple)', label: 'Fact' },
  user_preference: { bg: 'var(--blue-muted)', text: 'var(--blue)', label: 'Preference' },
  tool_preference: { bg: 'var(--blue-muted)', text: 'var(--blue)', label: 'Preference' },
  task_progress: { bg: 'var(--surface-3)', text: 'var(--fg-muted)', label: 'Note' },
  error_pattern: { bg: 'var(--surface-3)', text: 'var(--fg-muted)', label: 'Note' },
  conversation: { bg: 'var(--surface-3)', text: 'var(--fg-muted)', label: 'Note' },
}

function getCategoryStyle(cat: string) {
  return CATEGORY_COLORS[cat] || CATEGORY_COLORS.note
}

function ImportanceBar({ value, effective }: { value: number; effective?: number }) {
  const display = effective ?? value
  const pct = Math.round(display * 100)
  const color = pct >= 80 ? 'var(--green)' : pct >= 50 ? 'var(--amber)' : 'var(--fg-faint)'
  return (
    <div className="flex items-center gap-1.5" title={`Base: ${Math.round(value * 100)}% | Effective: ${pct}%`}>
      <div className="w-16 h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--surface-4)' }}>
        <div className="h-full rounded-full transition-all" style={{ width: `${pct}%`, background: color }} />
      </div>
      <span className="text-2xs font-mono" style={{ color: 'var(--fg-faint)' }}>{pct}%</span>
    </div>
  )
}

export default function MemoryPage() {
  const { sessionId } = useSession()
  return <SessionMemory key={sessionId} sessionId={sessionId} />
}

function SessionMemory({ sessionId }: { sessionId: string | null }) {
  const [tab, setTab] = useState<'preferences' | 'long' | 'short'>('preferences')
  const [longMemories, setLongMemories] = useState<any[]>([])
  const [shortMessages, setShortMessages] = useState<any[]>([])
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [isClearing, setIsClearing] = useState(false)
  const [isReflecting, setIsReflecting] = useState(false)
  const [reflectResult, setReflectResult] = useState<string | null>(null)

  const { data, reload: reloadMemories } = useApiQuery(async () => {
    const [longRes, shortRes] = await Promise.all([
      api.listMemories(50).catch(e => { console.error(e); return null }),
      sessionId ? api.listShortMemories(sessionId).catch(e => { console.error(e); return null }) : null,
    ])
    return { long: longRes?.memories ?? null, short: shortRes?.messages ?? null }
  }, [])

  useEffect(() => {
    if (!data) return
    if (data.long) setLongMemories(data.long)
    if (data.short) setShortMessages(data.short)
  }, [data])

  const handleDelete = async (memoryId: string) => {
    if (!confirm('删除这条记录？由它确认的偏好也会撤销，项目文件和原始对话仍会保留。')) return
    setDeletingId(memoryId)
    try { await api.deleteMemory(memoryId); setLongMemories(prev => prev.filter(m => (m.id || m.memory_id) !== memoryId)) }
    catch (e) { console.error(e) } finally { setDeletingId(null) }
  }
  const handleClearAll = async () => {
    if (!confirm('清空所有工作区的长期记录、生效偏好和待确认提案？项目文件和原始对话仍会保留。此操作不可撤销。')) return
    setIsClearing(true)
    try { await api.clearMemories(); setLongMemories([]) }
    catch (e) { console.error(e) } finally { setIsClearing(false) }
  }
  const handleReflect = async () => {
    setIsReflecting(true)
    setReflectResult(null)
    try {
      const r = await api.runReflection(7, 50, sessionId)
      if (r.error || r.reason) {
        setReflectResult(r.error || r.reason || 'Unknown result')
      } else {
        setReflectResult(`已查看 ${r.memories_reviewed} 条笔记，生成 ${r.patterns_proposed} 条待确认提案。请前往「偏好」查看。`)
        reloadMemories()
      }
    } catch (e: any) {
      setReflectResult(`Error: ${e.message || 'Unknown error'}`)
    } finally { setIsReflecting(false) }
  }

  const displayMemories = longMemories

  const catCounts = longMemories.reduce((acc: Record<string, number>, m: any) => {
    const cat = m.category || 'unknown'
    acc[cat] = (acc[cat] || 0) + 1
    return acc
  }, {})

  return (
    <div className="flex-1 flex flex-col overflow-hidden">
      <div className="px-6 py-4 flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold" style={{ color: 'var(--fg)', letterSpacing: '-0.02em' }}>记忆</h1>
          <p className="text-xs mt-0.5" style={{ color: 'var(--fg-muted)' }}>长期记录不会自动成为偏好。确认后，偏好会在新会话中继续生效。</p>
        </div>
        {tab === 'long' && (
          <div className="flex items-center gap-2">
            <button onClick={handleReflect} disabled={isReflecting || !sessionId || longMemories.length === 0} className="btn-ghost text-xs flex items-center gap-1" style={{ color: 'var(--cyan)' }}>
              {isReflecting ? <Loader2 size={12} className="animate-spin" /> : <Sparkles size={12} />}
              整理当前项目
            </button>
            <button onClick={handleClearAll} disabled={isClearing} className="btn-ghost text-xs flex items-center gap-1" style={{ color: 'var(--red)' }}>
              {isClearing ? <Loader2 size={12} className="animate-spin" /> : '清空全部'}
            </button>
          </div>
        )}
      </div>

      <div className="flex-1 overflow-y-auto px-6 py-4 space-y-4">
        {}
        <div className="flex gap-1 p-1 rounded-lg w-fit" style={{ background: 'var(--surface-2)' }}>
          {(['preferences', 'long', 'short'] as const).map(t => (
            <button key={t} onClick={() => setTab(t)} className="px-3 py-1.5 rounded-md text-sm font-medium transition-all duration-150" style={{ background: tab === t ? 'var(--accent)' : 'transparent', color: tab === t ? 'white' : 'var(--fg-muted)' }}>
              {t === 'preferences' ? '偏好' : t === 'long' ? `全部工作区记录 (${longMemories.length})` : `当前会话 (${shortMessages.length})`}
            </button>
          ))}
        </div>

        {}
        {tab === 'long' && longMemories.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(catCounts).map(([cat, count]) => {
              const style = getCategoryStyle(cat)
              return (
                <span key={cat} className="px-2 py-0.5 rounded-full text-2xs font-medium" style={{ background: style.bg, color: style.text }}>
                  {style.label}: {count}
                </span>
              )
            })}
          </div>
        )}

        {}
        {tab === 'long' && reflectResult && (
          <div className="text-xs px-3 py-2 rounded-lg" style={{ background: 'var(--cyan-muted)', color: 'var(--cyan)' }}>
            {reflectResult}
            <button onClick={() => setReflectResult(null)} className="ml-2 underline">dismiss</button>
          </div>
        )}

        {}
        <div className="space-y-1.5">
          {tab === 'preferences' ? <PreferencePanel sessionId={sessionId} /> : tab === 'long' ? (
            displayMemories.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-16 gap-3">
                <div className="w-12 h-12 rounded-lg flex items-center justify-center" style={{ background: 'var(--surface-2)' }}><Brain size={24} style={{ color: 'var(--fg-faint)' }} /></div>
                <p className="text-sm" style={{ color: 'var(--fg-muted)' }}>No long-term memories.</p>
              </div>
            ) : displayMemories.map((m, i) => {
              const memId = m.id || m.memory_id || ''
              const catStyle = getCategoryStyle(m.category)
              return (
                <div key={memId || i} className="p-3 rounded-lg group transition-colors" style={{ background: 'var(--surface-2)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-card), var(--card-highlight)' }} onMouseEnter={e => e.currentTarget.style.background = 'var(--surface-3)'} onMouseLeave={e => e.currentTarget.style.background = 'var(--surface-2)'}>
                  <div className="flex items-center gap-2 mb-1.5">
                    <span className="px-1.5 py-0.5 rounded text-2xs font-medium" style={{ background: catStyle.bg, color: catStyle.text }}>{catStyle.label}</span>
                    <span className="text-xs text-[var(--fg-muted)]">已记录 #{memId}</span>
                    <ImportanceBar value={m.importance || 0.5} effective={m.effective_importance} />
                    {m.access_count > 0 && (
                      <span className="flex items-center gap-0.5 text-2xs" style={{ color: 'var(--fg-faint)' }} title={`${m.access_count} times accessed`}>
                        <Zap size={9} /> {m.access_count}
                      </span>
                    )}
                    <div className="ml-auto flex items-center gap-2">
                      {memId && <button aria-label={`删除记录 ${memId}`} onClick={() => handleDelete(memId)} disabled={deletingId === memId} className="p-1 rounded transition-all opacity-0 group-hover:opacity-100" style={{ color: 'var(--fg-faint)' }} onMouseEnter={e => { e.currentTarget.style.color = 'var(--red)'; e.currentTarget.style.background = 'var(--red-muted)' }} onMouseLeave={e => { e.currentTarget.style.color = 'var(--fg-faint)'; e.currentTarget.style.background = 'transparent' }}>{deletingId === memId ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}</button>}
                    </div>
                  </div>
                  <p className="text-sm" style={{ color: 'var(--fg)' }}>{m.content || m.text || JSON.stringify(m)}</p>
                </div>
              )
            })
          ) : (
            shortMessages.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-16 gap-3">
                <div className="w-12 h-12 rounded-lg flex items-center justify-center" style={{ background: 'var(--surface-2)' }}><Brain size={24} style={{ color: 'var(--fg-faint)' }} /></div>
                <p className="text-sm" style={{ color: 'var(--fg-muted)' }}>No conversation history.</p>
              </div>
            ) : shortMessages.map((m, i) => (
              <div key={i} className="rounded-lg px-3 py-2 text-sm animate-slide-up" style={{ animationDelay: `${i * 20}ms`, background: m.role === 'user' ? 'var(--accent-subtle)' : 'var(--surface-1)', border: `1px solid ${m.role === 'user' ? 'var(--accent-muted)' : 'var(--border)'}`, marginLeft: m.role === 'user' ? '2rem' : 0, marginRight: m.role !== 'user' ? '2rem' : 0 }}>
                <p className="text-xs mb-1 font-medium" style={{ color: m.role === 'user' ? 'var(--accent)' : 'var(--fg-faint)' }}>{m.role}</p>
                <p style={{ color: 'var(--fg)' }}>{m.content}</p>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  )
}
