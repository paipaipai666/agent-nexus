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

test('首次连接模型可原地修正密钥，验证后回到原草稿', async ({ page }) => {
  await stubExternalFonts(page)
  installMockWebSocket(page)
  await mockApi(page)
  await mockDegradedHealth(page)
  const attempts: string[] = []
  await page.route('**/api/config/llm/connect', async route => {
    const { api_key, model_id } = route.request().postDataJSON()
    attempts.push(model_id)
    if (api_key === 'fixture-valid-key') {
      await route.fulfill({ json: { status: 'connected', active_model: 'fixture/demo', model_id: 'demo' } })
    } else {
      await route.fulfill({ status: 401, json: { error: { code: 'provider_auth', message: '请检查 API 密钥' } } })
    }
  })
  await page.goto('/')
  const composer = page.getByRole('textbox', { name: '消息输入' })
  await composer.fill('请先梳理这个项目的模块')
  await page.getByRole('button', { name: '连接模型', exact: true }).click()
  await page.getByLabel('服务地址', { exact: true }).fill('http://127.0.0.1:43210/v1')
  await page.getByLabel('模型 ID', { exact: true }).fill('demo')
  const key = page.getByLabel('API 密钥', { exact: true })
  await key.fill('fixture-invalid-key')
  const connect = page.getByRole('button', { name: '验证并使用模型' })
  await connect.click()
  await expect(page.getByRole('alert')).toContainText('请检查 API 密钥')
  await key.fill('fixture-valid-key')
  await connect.click()
  await expect(page.getByText('模型已连接', { exact: false })).toBeVisible()
  await expect(composer).toBeFocused()
  await expect(composer).toHaveValue('请先梳理这个项目的模块')
  await expect(page).toHaveURL(/\/$/)
  expect(attempts).toEqual(['demo', 'demo'])
})
