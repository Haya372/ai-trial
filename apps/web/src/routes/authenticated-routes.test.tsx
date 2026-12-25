import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccount, getMe } from '../api/generated'
import ErrorFallback from '../components/ErrorFallback'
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
  // router.tsx と同じく、予期しないエラーは ErrorFallback で表示する
  const router = createRouter({
    routeTree,
    history: createBrowserHistory(),
    defaultErrorComponent: ErrorFallback,
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

function mockAccountOk() {
  vi.mocked(getAccount).mockResolvedValue({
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
}

beforeEach(() => {
  // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  vi.resetAllMocks()
  useAuthStore.setState({ user: null })
  window.history.replaceState(null, '', '/')
})

// 再読み込み・直接アクセスではストアが空の状態から始まる
describe('認証が必要なルートの再読み込み', () => {
  it('セッションが有効なら、ユーザーを復元してその画面を表示する', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({
      status: 200,
      data: user,
      headers: new Headers(),
    })
    mockAccountOk()

    renderAt('/settings/account')

    expect(
      await screen.findByRole('region', { name: 'メールアドレス' }),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/settings/account')
    expect(useAuthStore.getState().user).toEqual(user)
  })

  it('セッションが無効（401）なら、ログイン画面へ遷移する', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({
      status: 401,
      data: { code: 'UNAUTHORIZED', message: 'unauthorized' },
      headers: new Headers(),
    } as never)

    renderAt('/settings/account')

    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(useAuthStore.getState().user).toBeNull()
    expect(getAccount).not.toHaveBeenCalled()
  })

  it('セッション確認が500で失敗したら、エラー画面を表示する', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({
      status: 500,
      data: { code: 'INTERNAL_ERROR', message: 'internal error' },
      headers: new Headers(),
    } as never)

    renderAt('/settings/account')

    expect(
      await screen.findByText('予期しないエラーが発生しました'),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/settings/account')
    expect(getAccount).not.toHaveBeenCalled()
  })

  it('セッション確認が通信エラーで失敗したら、エラー画面を表示する', async () => {
    vi.mocked(getMe).mockRejectedValueOnce(new TypeError('Failed to fetch'))

    renderAt('/settings/account')

    expect(
      await screen.findByText('予期しないエラーが発生しました'),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/settings/account')
  })

  it('エラー画面で再試行し、セッションが有効ならその画面を表示する', async () => {
    vi.mocked(getMe)
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValueOnce({
        status: 200,
        data: user,
        headers: new Headers(),
      })
    mockAccountOk()

    renderAt('/settings/account')
    fireEvent.click(await screen.findByRole('button', { name: '再試行' }))

    expect(
      await screen.findByRole('region', { name: 'メールアドレス' }),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/settings/account')
  })

  it('ストアにユーザーがいれば、セッションを確認せずに表示する', async () => {
    useAuthStore.setState({ user })
    mockAccountOk()

    renderAt('/settings/account')

    expect(
      await screen.findByRole('region', { name: 'メールアドレス' }),
    ).toBeInTheDocument()
    expect(getMe).not.toHaveBeenCalled()
  })
})
