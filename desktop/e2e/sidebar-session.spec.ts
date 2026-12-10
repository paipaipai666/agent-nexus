import { test, expect, backendTimestamp, type RecentSession } from './fixtures'

const workspace = 'C:/project'

test.describe('Sidebar session visibility', () => {
  test.use({ selectedProject: workspace })

  test('shows session in sidebar immediately after first message', async ({ page, mocks }) => {
    const { api, ws } = mocks

    const sidebar = page.getByRole('complementary', { name: 'Chat sessions' })
    await expect(sidebar).toBeVisible()

    const sessionButtons = sidebar.locator('button').filter({ hasText: /New session|test message/ })
    await expect(sessionButtons).toHaveCount(0)

    api.setRecentSessions([
      {
        session_id: 'session_test_1',
        created_at: backendTimestamp(),
        updated_at: backendTimestamp(),
        last_message_at: backendTimestamp(),
        preview: 'Hello, this is a test message',
        profile: null,
        workspace_path: workspace,
      },
    ])

    const textarea = page.locator('textarea')
    await textarea.fill('Hello, this is a test message')
    await textarea.press('Enter')

    await expect.poll(async () => {
      const sent = await ws.getSentMessages()
      return sent.some((m: any) => m.type === 'send_message' && m.content === 'Hello, this is a test message')
    }).toBe(true)

    await expect(sidebar.locator('button').filter({ hasText: 'Hello, this is a test message' })).toBeVisible({ timeout: 5_000 })
  })

  test('sidebar refreshes on session-updated event', async ({ page, mocks }) => {
    const { api } = mocks

    const sidebar = page.getByRole('complementary', { name: 'Chat sessions' })
    const earlier = backendTimestamp(new Date(Date.now() - 3_600_000))
    const now = backendTimestamp()

    const oldSession: RecentSession = {
      session_id: 'session_old',
      created_at: earlier,
      updated_at: earlier,
      last_message_at: earlier,
      preview: 'Old conversation',
      profile: null,
      workspace_path: workspace,
    }
    const newSession: RecentSession = {
      session_id: 'session_new',
      created_at: now,
      updated_at: now,
      last_message_at: now,
      preview: 'Brand new conversation',
      profile: null,
      workspace_path: workspace,
    }

    api.setRecentSessions([oldSession])
    await page.evaluate(() => window.dispatchEvent(new Event('session-updated')))
    await expect(sidebar.locator('button').filter({ hasText: 'Old conversation' })).toBeVisible({ timeout: 5_000 })

    api.setRecentSessions([newSession, oldSession])
    await page.evaluate(() => window.dispatchEvent(new Event('session-updated')))
    await expect(sidebar.locator('button').filter({ hasText: 'Brand new conversation' })).toBeVisible({ timeout: 5_000 })
  })
})
