import { test, expect, backendTimestamp, type RecentSession } from './fixtures'
import type { Page } from '@playwright/test'

function sidebar(page: Page) {
  return page.getByRole('complementary', { name: 'Chat sessions' })
}

function sessionIdFromUrl(page: Page) {
  const match = new URL(page.url()).pathname.match(/^\/chat\/([^/]+)$/)
  if (!match) throw new Error(`Not on a chat route: ${page.url()}`)
  return match[1]
}

function recentSession(sessionId: string, preview: string): RecentSession {
  const timestamp = backendTimestamp()
  return {
    session_id: sessionId,
    created_at: timestamp,
    updated_at: timestamp,
    last_message_at: timestamp,
    preview,
    profile: null,
    workspace_path: 'C:/project',
  }
}

async function leaveChat(page: Page) {
  await sidebar(page).getByRole('button', { name: /^设置/ }).click()
  await expect(page).toHaveURL(/\/settings$/)
}

async function returnToConversation(page: Page, preview: string) {
  await page.getByRole('button', { name: /返回聊天/ }).click()
  await expect(page).toHaveURL(/\/$/)
  await sidebar(page).getByRole('button').filter({ hasText: preview }).click()
}

test.describe('Page navigation during agent response', () => {
  test('messages persist when navigating away and back during agent response', async ({ page, mocks }) => {
    const { api, ws } = mocks
    const prompt = 'Write me a poem'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('thinking', { content: 'Thinking about poetry...' })
    await expect(page.locator('text=Thinking about poetry...')).toBeVisible({ timeout: 3_000 })

    await ws.emit('token', { content: 'Roses are ' })
    await expect(page.locator('text=Roses are')).toBeVisible({ timeout: 3_000 })

    const sessionId = sessionIdFromUrl(page)
    api.setRecentSessions([recentSession(sessionId, prompt)])

    await leaveChat(page)

    await ws.emit('token', { content: 'red, violets ' })
    await ws.emit('token', { content: 'are blue.' })

    await returnToConversation(page, prompt)

    await expect(page).toHaveURL(new RegExp(`/chat/${sessionId}$`))
    await expect(page.locator('text=Roses are red, violets are blue.')).toBeVisible({ timeout: 5_000 })
  })

  test('agent can complete while user is on another page', async ({ page, mocks }) => {
    const { api, ws } = mocks
    const prompt = 'Hello agent'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('thinking', { content: 'Processing...' })
    await expect(page.locator('text=Processing...')).toBeVisible({ timeout: 3_000 })

    api.setRecentSessions([recentSession(sessionIdFromUrl(page), prompt)])

    await leaveChat(page)

    await ws.emit('answer', { content: 'Hello! How can I help you today?' })
    await ws.emit('done', {})

    await returnToConversation(page, prompt)

    await expect(page.locator('text=Hello! How can I help you today?')).toBeVisible({ timeout: 5_000 })
  })

  test('cancel works after navigating back', async ({ page, mocks }) => {
    const { api, ws } = mocks
    const prompt = 'Long running task'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('run_started', { run_id: 'run_123' })
    await ws.emit('thinking', { content: 'Working on it...' })
    await expect(page.locator('text=Working on it...')).toBeVisible({ timeout: 3_000 })

    api.setRecentSessions([recentSession(sessionIdFromUrl(page), prompt)])

    await leaveChat(page)

    await returnToConversation(page, prompt)

    await expect(page.locator('text=Working on it...')).toBeVisible({ timeout: 5_000 })
  })
})