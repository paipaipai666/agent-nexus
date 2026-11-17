export default function ProviderSetupCard({ onOpenSettings }: { onOpenSettings: () => void }) {
  return (
    <div role="status" className="flex items-start gap-3 rounded-lg px-3 py-2 text-sm"
      style={{ background: 'var(--surface-2)', color: 'var(--fg-secondary)', border: '1px solid var(--border)' }}>
      <div className="flex-1 space-y-1">
        <p className="font-medium" style={{ color: 'var(--fg)' }}>尚未配置模型提供商</p>
        <p>消息还发不出去：先添加提供商与 API 密钥并保存，然后重新发送。当前会话与草稿都还在。</p>
      </div>
      <button type="button" className="btn-ghost shrink-0" onClick={onOpenSettings}>打开提供商设置</button>
    </div>
  )
}
