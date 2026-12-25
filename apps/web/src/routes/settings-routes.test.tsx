import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccount, getMe } from '../api/generated'
import { routeTree } from '../routeTree.gen'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return { ...actual, getAccount: vi.fn(), getMe: vi.fn() }
})

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'alice@example.com',
  displayName: 'Alice',
}

function renderAt(url: string) {
  window.history.replaceState(null, '', url)
  const router = createRouter({ routeTree, history: createBrowserHistory() })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  useAuthStore.setState({ user: null })
  window.history.replaceState(null, '', '/')
})

describe('/settings/account', () => {
  it('ログイン中ならアカウント設定画面を表示する', async () => {
    useAuthStore.setState({ user })
    vi.mocked(getAccount).mockResolvedValueOnce({
      status: 200,
      data: {
        ...user,
        hasPassword: true,
        identities: [],
        twoFactor: { enabled: false },
        sessionIssuedVia: 'password',
      },
      headers: new Headers(),
    })

    renderAt('/settings/account')

    expect(
      await screen.findByRole('region', { name: 'メールアドレス' }),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/settings/account')
  })

  it('未ログインならログイン画面へ遷移する', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({
      status: 401,
      data: { code: 'UNAUTHORIZED', message: 'unauthorized' },
      headers: new Headers(),
    } as never)

    renderAt('/settings/account')

    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(getAccount).not.toHaveBeenCalled()
  })

  it('取得で401を返したら、アカウント設定画面を履歴に残さずログイン画面へ遷移する', async () => {
    useAuthStore.setState({ user })
    vi.mocked(getAccount).mockResolvedValueOnce({
      status: 401,
      data: { code: 'UNAUTHORIZED', message: 'unauthorized' },
      headers: new Headers(),
    } as never)
    const historyLength = window.history.length

    renderAt('/settings/account')

    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(useAuthStore.getState().user).toBeNull()
    // 戻るで /settings/account に戻ると、認証ガードでまたログイン画面へ送られる
    expect(window.history.length).toBe(historyLength)
  })
})
