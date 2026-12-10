import { useEffect, useRef, useState, type FormEvent } from 'react'
import { api } from '../../services/api'

const presets = {
  custom: { name: '', url: '' },
  openai: { name: 'OpenAI', url: 'https://api.openai.com/v1' },
  anthropic: { name: 'Anthropic', url: 'https://api.anthropic.com/v1' },
}

interface ProviderSetupCardProps {
  onOpenSettings: () => void
  onConnected: (modelId: string) => void
}

export default function ProviderSetupCard({ onOpenSettings, onConnected }: ProviderSetupCardProps) {
  const [open, setOpen] = useState(false)
  const [preset, setPreset] = useState<keyof typeof presets>('custom')
  const [name, setName] = useState('')
  const [serviceUrl, setServiceUrl] = useState('')
  const [modelId, setModelId] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [connecting, setConnecting] = useState(false)
  const requestRef = useRef<AbortController | null>(null)

  useEffect(() => () => requestRef.current?.abort(), [])

  const connect = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (requestRef.current) return
    const controller = new AbortController()
    requestRef.current = controller
    setConnecting(true)
    setError(null)
    try {
      const result = await api.connectLlmProvider({ name, base_url: serviceUrl, model_id: modelId, api_key: apiKey }, controller.signal)
      if (!controller.signal.aborted) {
        setApiKey('')
        onConnected(result.model_id)
      }
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '模型连接失败，请稍后重试。')
    } finally {
      requestRef.current = null
      if (!controller.signal.aborted) setConnecting(false)
    }
  }

  return (
    <div className="rounded-lg p-3 text-sm space-y-3"
      style={{ background: 'var(--surface-2)', color: 'var(--fg-secondary)', border: '1px solid var(--border)' }}>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div role="status" className="space-y-1">
          <p className="font-medium" style={{ color: 'var(--fg)' }}>尚未配置模型提供商</p>
          <p>验证模型连接后就可以发送。当前会话与草稿都还在。</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {!open && <button type="button" className="btn-primary" onClick={() => setOpen(true)}>连接模型</button>}
          <button type="button" className="btn-ghost" disabled={connecting} onClick={onOpenSettings}>打开提供商设置</button>
        </div>
      </div>
      {open && <form onSubmit={connect} className="space-y-3" aria-label="连接模型">
        <fieldset disabled={connecting} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="grid gap-1">服务
            <select className="input-field min-w-0" value={preset} onChange={event => {
              const value = event.target.value as keyof typeof presets
              setPreset(value)
              setServiceUrl(presets[value].url)
              setName(presets[value].name)
              setApiKey('')
              setError(null)
            }}>
              <option value="custom">自定义或本地服务</option>
              <option value="openai">OpenAI</option>
              <option value="anthropic">Anthropic</option>
            </select>
          </label>
          <label className="grid gap-1">服务地址
            <input className="input-field min-w-0" type="url" required value={serviceUrl} placeholder="http://localhost:11434/v1" onChange={event => { setServiceUrl(event.target.value); setApiKey('') }} />
          </label>
          <label className="grid gap-1">模型 ID
            <input className="input-field min-w-0" required value={modelId} onChange={event => setModelId(event.target.value)} />
          </label>
          <label className="grid gap-1">API 密钥
            <input className="input-field min-w-0" type="password" autoComplete="off" value={apiKey} placeholder="无需密钥的服务可留空" onChange={event => setApiKey(event.target.value)} />
          </label>
          <label className="grid gap-1">提供商名称（可选）
            <input className="input-field min-w-0" value={name} placeholder="默认使用服务主机名" onChange={event => setName(event.target.value)} />
          </label>
        </fieldset>
        {error && <p role="alert" style={{ color: 'var(--red)' }}>{error}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <button type="submit" className="btn-primary" disabled={connecting}>{connecting ? '正在验证模型…' : '验证并使用模型'}</button>
          <button type="button" className="btn-ghost" disabled={connecting} onClick={() => { setOpen(false); setApiKey(''); setError(null) }}>取消</button>
        </div>
      </form>}
    </div>
  )
}
