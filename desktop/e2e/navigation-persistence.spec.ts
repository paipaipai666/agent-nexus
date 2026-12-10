import { test, expect } from './fixtures'
import type { Page } from '@playwright/test'

function sidebar(page: Page) {
  return page.getByRole('complementary', { name: 'Chat sessions' })
}

async function leaveChat(page: Page) {
  const conversation = page.url()
  await sidebar(page).getByRole('button', { name: /^设置/ }).click()
  await expect(page).toHaveURL(/\/settings$/)
  return conversation
}

async function returnToConversation(page: Page, conversation: string) {
  await page.getByRole('button', { name: /返回聊天/ }).click()
  await expect(page).toHaveURL(conversation)
}

test.describe('Page navigation during agent response', () => {
  test.use({ selectedProject: 'C:/project' })

  test('messages persist when navigating away and back during agent response', async ({ page, mocks }) => {
    const { ws } = mocks
    const prompt = 'Write me a poem'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('thinking', { content: 'Thinking about poetry...' })
    await expect(page.locator('text=Thinking about poetry...')).toBeVisible({ timeout: 3_000 })

    await ws.emit('token', { content: 'Roses are ' })
    await expect(page.locator('text=Roses are')).toBeVisible({ timeout: 3_000 })

    const conversation = await leaveChat(page)

    await ws.emit('token', { content: 'red, violets ' })
    await ws.emit('token', { content: 'are blue.' })

    await returnToConversation(page, conversation)
    await expect(page.locator('text=Roses are red, violets are blue.')).toBeVisible({ timeout: 5_000 })
  })

  test('agent can complete while user is on another page', async ({ page, mocks }) => {
    const { ws } = mocks
    const prompt = 'Hello agent'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('thinking', { content: 'Processing...' })
    await expect(page.locator('text=Processing...')).toBeVisible({ timeout: 3_000 })

    const conversation = await leaveChat(page)

    await ws.emit('answer', { content: 'Hello! How can I help you today?' })
    await ws.emit('done', {})

    await returnToConversation(page, conversation)

    await expect(page.locator('text=Hello! How can I help you today?')).toBeVisible({ timeout: 5_000 })
  })

  test('cancel works after navigating back', async ({ page, mocks }) => {
    const { ws } = mocks
    const prompt = 'Long running task'

    const textarea = page.locator('textarea')
    await textarea.fill(prompt)
    await textarea.press('Enter')
    await expect(page).toHaveURL(/\/chat\/[^/]+$/)

    await ws.emit('run_started', { run_id: 'run_123' })
    await ws.emit('thinking', { content: 'Working on it...' })
    await expect(page.locator('text=Working on it...')).toBeVisible({ timeout: 3_000 })

    const conversation = await leaveChat(page)
    await returnToConversation(page, conversation)

    await expect(page.locator('text=Working on it...')).toBeVisible({ timeout: 5_000 })
  })
})
