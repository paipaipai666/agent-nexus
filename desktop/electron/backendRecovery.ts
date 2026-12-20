const STARTUP_POLL_MS = 75
const STARTUP_TIMEOUT_MS = 120_000

export async function waitForBackend(alive: () => boolean, healthy: () => Promise<boolean>): Promise<boolean> {
  const deadline = Date.now() + STARTUP_TIMEOUT_MS
  while (alive() && Date.now() < deadline) {
    if (await healthy()) return alive()
    await new Promise(resolve => setTimeout(resolve, STARTUP_POLL_MS))
  }
  return false
}

interface BackendActions {
  healthy: () => Promise<boolean>
  stop: () => Promise<void>
  start: () => Promise<boolean>
}

export class BackendRecovery {
  private pending: Promise<boolean> | null = null
  constructor(private readonly actions: BackendActions) {}

  recover(): Promise<boolean> {
    if (this.pending) return this.pending
    this.pending = this.performRecovery().finally(() => { this.pending = null })
    return this.pending
  }

  private async performRecovery(): Promise<boolean> {
    if (await this.actions.healthy()) return true
    await this.actions.stop()
    return this.actions.start()
  }
}
