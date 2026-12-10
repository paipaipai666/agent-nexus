import { test, expect, installMockWebSocket, mockApi, stubExternalFonts } from './fixtures'

test('先明确项目目录再发送首条消息，选择目录不会丢失草稿', async ({ page }) => {
  await stubExternalFonts(page)
  const ws = installMockWebSocket(page)
  await mockApi(page)
  const createdWorkspaces: unknown[] = []
  await page.route('**/api/session', async route => {
    if (route.request().method() !== 'POST') return route.fallback()
    const { workspace } = route.request().postDataJSON()
    createdWorkspaces.push(workspace)
    await route.fulfill({ json: { session_id: 'session-workspace', workspace } })
  })
  await page.goto('/')

  const composer = page.getByRole('textbox', { name: '消息输入' })
  await composer.fill('请查看项目结构')
  await composer.press('Enter')
  await expect(page.getByRole('alert')).toContainText('请先打开项目文件夹')
  await expect(composer).toHaveValue('请查看项目结构')
  expect(createdWorkspaces).toEqual([])

  page.once('dialog', dialog => dialog.accept('/projects/sample-app'))
  await page.getByRole('button', { name: '打开项目文件夹', exact: true }).click()
  await expect(page.getByRole('button', { name: '更换项目文件夹 /projects/sample-app' })).toBeVisible()
  await expect(composer).toHaveValue('请查看项目结构')
  expect(createdWorkspaces).toEqual([])

  await page.getByRole('button', { name: /理解这个项目/ }).click()
  await expect(composer).toHaveValue(/只查看项目，不要修改文件/)
  expect(createdWorkspaces).toEqual([])
  const prompt = await composer.inputValue()
  await page.getByRole('button', { name: '发送消息', exact: true }).click()
  await expect.poll(() => createdWorkspaces).toEqual(['/projects/sample-app'])
  await expect.poll(ws.getSentMessages).toEqual(expect.arrayContaining([
    expect.objectContaining({ type: 'send_message', content: prompt }),
  ]))
})

test('从侧栏添加首个项目时衔接未选择工作区的草稿', async ({ page }) => {
  await stubExternalFonts(page)
  installMockWebSocket(page)
  await mockApi(page)
  await page.goto('/')

  const composer = page.getByRole('textbox', { name: '消息输入' })
  await composer.fill('保留这个项目草稿')
  page.once('dialog', dialog => dialog.accept('/projects/side-project'))
  await page.getByRole('complementary', { name: 'Chat sessions' })
    .getByRole('button', { name: '添加项目文件夹…', exact: true }).click()
  await expect(page.getByRole('button', { name: '更换项目文件夹 /projects/side-project' })).toBeVisible()
  await expect(composer).toHaveValue('保留这个项目草稿')
})
