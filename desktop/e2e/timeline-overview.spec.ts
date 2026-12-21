import { test, expect } from './fixtures'

test('timeline summarizes historical streams and inspects failures without losing the step', async ({ page, mocks }, testInfo) => {
  mocks.api.setRecentSessions([{ session_id: 's1', question: '岗位调研', updated_at: 1 }])
  const events: { id: number; ts: number; seq: number; run_id: string; step_id: number; event_type: string; payload: Record<string, unknown> }[] = []
  const add = (step_id: number, event_type: string, payload: Record<string, unknown>) => {
    const id = events.length + 1
    events.push({ id, seq: id, ts: 1797838104 + step_id, run_id: 'run_demo', step_id, event_type, payload })
  }
  for (const [step, latency, input, output, hits, chunks, calls] of [[1, 3037, 17555, 199, 8192, 20, 3], [2, 2014, 17848, 121, 17536, 18, 1], [3, 6103, 18029, 668, 17792, 297, 0]]) {
    for (let i = 0; i < chunks; i++) add(step, 'token', { content: '片段' })
    add(step, 'turn_journal', { event: 'LLM_CALL', model: 'agnes-3.0-flash', input_tokens: input, output_tokens: output, cache_hit_tokens: hits, latency_ms: latency })
    for (let i = 0; i < calls; i++) {
      const name = step === 1 ? 'web_search' : 'web_fetch'
      add(step, 'tool_start', { name })
      add(step, 'tool_done', { name, error: false, result: `Web ${step === 1 ? 'search' : 'fetch'} unavailable: tavily_api_key is not configured.` })
    }
  }
  add(0, 'run_finished', { status: 'blocked', reason: '未能取得可核实的外部来源。' })
  await page.route('**/api/session/s1/events*', async route => {
    const url = new URL(route.request().url())
    const rows = events.filter(e => e.id > Number(url.searchParams.get('after')))
    await route.fulfill({ json: { session_id: 's1', events: rows, count: rows.length, last_id: events.length } })
  })
  await page.route('**/api/session/s1/context/**', route => route.fulfill({ json: {} }))
  await page.goto('/chat/s1/timeline')
  await expect(page.getByTestId('timeline-step')).toHaveCount(3)
  await expect(page.getByText('已合并 335 个片段')).toBeVisible()
  await expect(page.getByText('4 次失败')).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath('timeline.png') })
  await page.getByRole('button', { name: '切换浅色主题' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await expect(page.locator('html')).not.toHaveClass(/theme-anim/)
  await page.screenshot({ path: testInfo.outputPath('timeline-light.png'), animations: 'disabled' })
  await page.getByRole('button', { name: '切换深色主题' }).click()
  await expect(page.locator('html')).not.toHaveClass(/theme-anim/)
  await page.getByRole('button', { name: '调用关系' }).click()
  const branches = page.getByRole('group', { name: '步骤 1 的调用关系' })
  await expect(branches.getByRole('button', { name: /web_search.*失败/ })).toHaveCount(3)
  await page.screenshot({ path: testInfo.outputPath('branches.png') })
  await page.getByRole('button', { name: '调用关系' }).click()
  await page.getByTestId('timeline-step').first().click()
  await expect(page.getByRole('region', { name: '工具结果' })).toContainText('tavily_api_key')
  await expect(page.getByText(/未记录此步骤的模型上下文/)).toBeVisible()
  await expect(page.getByRole('region', { name: '工具结果' })).toBeInViewport()
  await page.screenshot({ path: testInfo.outputPath('inspector.png') })
  await page.getByRole('button', { name: '关闭详情', exact: true }).click()
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.locator('#navigation-sidebar')).toHaveCSS('width', '0px')
  await page.getByRole('button', { name: '输出字符' }).click()
  await expect(page.getByText('670 字符')).toBeVisible()
  await expect.poll(() => page.locator('.tl-scroll').evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0)
  await page.screenshot({ path: testInfo.outputPath('timeline-narrow.png') })
  await page.getByRole('button', { name: '4 次失败' }).click()
  await expect(page.getByRole('region', { name: '工具结果' })).toContainText('tavily_api_key')
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.getByRole('button', { name: '执行详情' }).click()
  await expect(page.getByText('流式摘要', { exact: true })).toHaveCount(3)
  await page.getByText('原始事件').click()
  await expect(page.getByText('token', { exact: true })).toHaveCount(335)
})
