export async function importDesktopStorage(storage: Storage, read: () => Promise<Record<string, string>>) {
  const marker = 'agentnexus.mygo.imported.v1'
  if (storage.getItem(marker) === 'done') return
  const entries = await read()
  for (const [key, value] of Object.entries(entries)) {
    if (storage.getItem(key) === null) storage.setItem(key, value)
  }
  storage.setItem(marker, 'done')
}
