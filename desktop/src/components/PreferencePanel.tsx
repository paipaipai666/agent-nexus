import { useState } from 'react'
import { api, type Preference } from '../services/api'
import { useApiQuery } from '../hooks/useApiQuery'

const blank: Preference = { scope: 'user', key: '', body: '', revision: '' }
const scopeLabel = (scope: string) => scope === 'user' ? '个人全局' : scope === 'workspace' ? '项目私有' : '共享项目文件'
const muted = 'text-xs text-[var(--fg-muted)]'

export default function PreferencePanel({ sessionId }: { sessionId: string | null }) {
  const { data, error, loading, reload } = useApiQuery(signal => api.preferences(sessionId, signal), [sessionId])
  const [draft, setDraft] = useState<Preference | null>(null)
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')

  async function apply(operation: () => Promise<unknown>) {
    setBusy(true)
    setFailure('')
    try {
      await operation()
      setDraft(null)
      reload()
    } catch (e) {
      setFailure(e instanceof Error ? e.message : '操作失败，请重试。')
    } finally {
      setBusy(false)
    }
  }

  if (error) return <div role="alert">{error.message} <button className="btn-ghost" onClick={reload}>重试</button></div>
  if (!data) return <p className={muted}>正在读取偏好…</p>
  const bytes = new TextEncoder().encode(draft?.body.trim() ?? '').length
  const readOnly = busy || loading
  const scoped = data.preferences.filter(item => item.scope === 'workspace')
  return (
    <section className="max-w-3xl space-y-6 text-sm" aria-label="长期偏好">
      <div className="space-y-2">
        <div className="flex items-center justify-between gap-3">
          <h2 className="text-base font-medium">生效偏好</h2>
          {!draft && <button className="btn-primary" disabled={readOnly} onClick={() => setDraft(blank)}>添加偏好</button>}
        </div>
        <p className={muted}>启用读取时，偏好会随下一轮请求发送给模型。每个范围最多 6 条，同名偏好优先使用项目私有值。</p>
        <p className={`${muted} break-all`}>个人全局 {data.preferences.length - scoped.length}/6 · {sessionId ? `项目私有 ${scoped.length}/6 · ${data.workspace}` : '打开会话后可管理项目私有偏好'}</p>
        {sessionId && <div className="flex flex-wrap gap-4 items-center">
          <span className={muted}>当前会话</span>
          {(['read', 'write'] as const).map(name => <label className="flex gap-2 items-center" key={name}>
            <input type="checkbox" disabled={readOnly || !!draft} checked={data[name]} onChange={() => apply(() => api.setMemoryAccess(sessionId, name === 'read' ? !data.read : data.read, name === 'write' ? !data.write : data.write))} />
            {name === 'read' ? '读取记忆' : '写入记忆'}
          </label>)}
        </div>}
        {data.usage.unavailable && <p role="status">上轮部分记忆读取失败，已跳过。</p>}
        {data.usage.limited && <p role="status">上轮记忆超出预算，部分内容已省略。</p>}
      </div>
      {failure && <div role="alert" className="text-[var(--red)]">{failure} <button className="btn-ghost" onClick={() => { setFailure(''); setDraft(null); reload() }}>刷新</button></div>}
      {draft && <form className="space-y-3 p-4 bg-[var(--surface-2)] rounded-lg" onSubmit={e => {
        e.preventDefault()
        void apply(() => api.updatePreference(sessionId, 'PUT', draft))
      }}>
        <div className="flex flex-wrap gap-3">
          <select aria-label="适用范围" className="input-field flex-1" disabled={!!draft.revision} value={draft.scope} onChange={e => setDraft({ ...draft, scope: e.target.value === 'workspace' ? 'workspace' : 'user' })}>
            <option value="user">个人全局</option>
            {sessionId && <option value="workspace">项目私有</option>}
          </select>
          <input aria-label="偏好键" required className="input-field flex-1" placeholder="reply.language" disabled={!!draft.revision} maxLength={40} value={draft.key} onChange={e => setDraft({ ...draft, key: e.target.value })} />
        </div>
        <p className={muted}>偏好键以小写字母开头，最多 40 位，可用小写字母、数字、点、下划线和短横线。</p>
        <input aria-label="偏好内容" required className="input-field w-full" placeholder="例如，默认用中文回答" value={draft.body} onChange={e => setDraft({ ...draft, body: e.target.value })} />
        <div className="flex gap-2 items-center">
          <span className={`${muted} mr-auto`}>{bytes} / 128 字节</span>
          <button type="button" className="btn-ghost" onClick={() => setDraft(null)}>取消</button>
          <button type="submit" className="btn-primary" disabled={readOnly || !bytes || bytes > 128 || !/^[a-z][a-z0-9_.-]{0,39}$/.test(draft.key)}>{draft.revision ? '保存修改' : '保存并生效'}</button>
        </div>
      </form>}
      <fieldset disabled={readOnly || !!draft} className="space-y-4 min-w-0">
        {data.preferences.map(item => <div className="flex flex-wrap gap-2 items-center" key={item.revision}>
          <div className="flex-1 min-w-0 break-words">
            <p>{item.body}</p>
            <p className={muted}>{scopeLabel(item.scope)} · {item.key} · {item.source_id ? `记录 #${item.source_id}` : '手动设置'}{item.confirmed_at && ` · ${item.confirmed_at} UTC`}</p>
            {item.scope === 'user' && scoped.some(p => p.key === item.key) && <span className={muted}>当前项目使用同名私有偏好</span>}
            {data.usage.revisions?.includes(item.revision) && <span className="text-xs text-[var(--green)]">上轮已提供给模型</span>}
          </div>
          <button className="btn-ghost" onClick={() => setDraft(item)}>编辑</button>
          <button className="btn-ghost" onClick={() => { if (confirm(`撤销「${item.body}」？已发送的内容和原始记录仍会保留。`)) void apply(() => api.updatePreference(sessionId, 'DELETE', item)) }}>撤销</button>
        </div>)}
        {data.pending.length > 0 && <h2 className="text-base font-medium">待确认提案</h2>}
        {data.pending.map(item => {
          const previous = data.preferences.find(p => p.key === item.kind && p.scope === item.scope)
          return <div key={item.id} className="space-y-2 rounded-lg bg-[var(--surface-2)] p-3 break-words">
            <p className={muted}>{scopeLabel(item.scope)} · {item.kind} · 来源 {item.source.startsWith('session:') ? `会话 ${item.source.slice(8)}` : item.source_ids || item.source}</p>
            <p>{item.content}</p>
            {item.scope === 'project' && item.context && <p className={muted}>标签 {item.context}</p>}
            {previous && <p className={muted}>将替换「{previous.body}」</p>}
            {item.scope === 'project' && <p className={muted}>批准后写入 .agentnexus 项目文件，可能随仓库共享。</p>}
            <div className="flex gap-2">
              <button className="btn-ghost" onClick={() => apply(() => api.resolveMemory(sessionId, item.id, 'approve'))}>{item.source === 'preference' ? '确认偏好' : '批准保存'}</button>
              <button className="btn-ghost" onClick={() => apply(() => api.resolveMemory(sessionId, item.id, 'reject'))}>拒绝</button>
            </div>
          </div>
        })}
      </fieldset>
    </section>
  )
}
