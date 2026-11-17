import { test, expect, mockApi, mockDegradedHealth, installMockWebSocket, stubExternalFonts } from './fixtures'

test('未配置提供商时仍进入主界面，并从提示打开提供商设置', async ({ page }) => {
  await stubExternalFonts(page)
  installMockWebSocket(page)
  await mockApi(page)
  await mockDegradedHealth(page)
  await page.goto('/')

  await expect(page.getByText('尚未配置模型提供商')).toBeVisible()
  await expect(page.getByRole('textbox', { name: '消息输入' })).toBeVisible()

  await page.getByRole('button', { name: '打开提供商设置' }).click()
  await expect(page).toHaveURL(/\/settings$/)
})

test('提供商配置正常时不显示设置卡片', async ({ page }) => {
  await stubExternalFonts(page)
  installMockWebSocket(page)
  await mockApi(page)
  await page.goto('/')

  await expect(page.getByRole('textbox', { name: '消息输入' })).toBeVisible()
  await expect(page.getByText('尚未配置模型提供商')).toHaveCount(0)
})