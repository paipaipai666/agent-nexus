import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ProviderSetupCard from '../components/setup/ProviderSetupCard'

afterEach(() => cleanup())

it('names the missing provider and opens the settings it points at', () => {
  const onOpenSettings = vi.fn()
  render(<ProviderSetupCard onOpenSettings={onOpenSettings} />)

  expect(screen.getByText('尚未配置模型提供商')).toBeInTheDocument()
  expect(screen.getByText(/添加提供商与 API 密钥/)).toBeInTheDocument()
  expect(screen.getByText(/草稿都还在/)).toBeInTheDocument()

  screen.getByRole('button', { name: '打开提供商设置' }).click()
  expect(onOpenSettings).toHaveBeenCalledOnce()
})