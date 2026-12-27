import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeTwoFactorLogin, login } from '../api/generated'
import { routeTree } from '../routeTree.gen'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return {
    ...actual,
    login: vi.fn(),
    completeTwoFactorLogin: vi.fn(),
  }
})

const { mockToastSuccess } = vi.hoisted(() => ({
  mockToastSuccess: vi.fn(),
}))

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      error: vi.fn(),
      success: mockToastSuccess,
    }),
  }
})

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'alice@example.com',
  displayName: 'Alice',
}

function renderAt(url: string, state?: Record<string, unknown>) {
  if (state) {
    window.history.replaceState(state, '', url)
  } else {
    window.history.replaceState(null, '', url)
  }
  const router = createRouter({ routeTree, history: createBrowserHistory() })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  useAuthStore.getState().clearUser()
})

afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('login routes', () => {
  describe('ログイン画面 → 認証コード入力画面', () => {
    it('two_factor_required のとき /login/two-factor へ遷移する', async () => {
      vi.mocked(login).mockResolvedValueOnce(
        response(200, { status: 'two_factor_required' }),
      )
      renderAt('/login')
      await screen.findByRole('heading', { name: 'ログイン' })
      fireEvent.change(screen.getByLabelText('メールアドレス'), {
        target: { value: 'alice@example.com' },
      })
      fireEvent.change(screen.getByLabelText('パスワード'), {
        target: { value: 'Password1!' },
      })
      fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
      await waitFor(() => {
        expect(window.location.pathname).toBe('/login/two-factor')
      })
    })
  })

  describe('認証コード入力画面', () => {
    it('200 で / へ遷移する（getMe を呼ばずに表示できる）', async () => {
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user }),
      )
      renderAt('/login/two-factor')
      await screen.findByRole('heading', { name: '認証コードの入力' })
      fireEvent.change(screen.getByLabelText('認証コード'), {
        target: { value: '123456' },
      })
      fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
      await waitFor(() => {
        expect(window.location.pathname).toBe('/')
      })
      expect(useAuthStore.getState().user).toEqual(user)
    })

    it('410 で /login へ遷移し、お知らせを表示し、URLに含めず、履歴の状態から消す', async () => {
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(410, { code: 'GONE', message: 'x' }),
      )
      const router = renderAt('/login/two-factor')
      await screen.findByRole('heading', { name: '認証コードの入力' })
      fireEvent.change(screen.getByLabelText('認証コード'), {
        target: { value: '123456' },
      })
      fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
      // Navigates to /login with the notice
      expect(await screen.findByRole('alert')).toHaveTextContent(
        'ログインの有効期限が切れました。もう一度メールアドレスとパスワードを入力してください。',
      )
      expect(window.location.pathname).toBe('/login')
      expect(window.location.search).toBe('')
      // Clears notice from history state so it is not shown on reload
      await waitFor(() => {
        expect(router.state.location.state.loginNotice).toBeUndefined()
      })
      expect(screen.getByRole('alert')).toBeInTheDocument()
    })

    it('「ログイン画面へ戻る」をクリックすると /login へ遷移する', async () => {
      renderAt('/login/two-factor')
      await screen.findByRole('heading', { name: '認証コードの入力' })
      fireEvent.click(screen.getByRole('link', { name: 'ログイン画面へ戻る' }))
      await waitFor(() => {
        expect(window.location.pathname).toBe('/login')
      })
    })
  })
})
