import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  cancelSSOLink,
  completeSSOAuthorization,
  completeSSOLink,
  getAccount,
  getCurrentSSOLink,
} from '../api/generated'
import { routeTree } from '../routeTree.gen'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return {
    ...actual,
    completeSSOAuthorization: vi.fn(),
    getCurrentSSOLink: vi.fn(),
    completeSSOLink: vi.fn(),
    cancelSSOLink: vi.fn(),
    getAccount: vi.fn(),
  }
})

function renderAt(url: string) {
  window.history.replaceState(null, '', url)
  const router = createRouter({ routeTree, history: createBrowserHistory() })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

beforeEach(() => {
  // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('SSO routes', () => {
  it('callbackでエラーになったら、ログイン画面でエラーを表示し、遷移時の状態からは消す', async () => {
    const router = renderAt('/sso/callback?error=server_error&state=s')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'SSOでのログインに失敗しました。もう一度お試しください。',
    )
    expect(window.location.pathname).toBe('/login')
    expect(window.location.search).toBe('')
    // 再読み込みでメッセージを出さないよう、履歴の状態には残さない
    await waitFor(() => {
      expect(router.state.location.state.ssoError).toBeUndefined()
    })
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })

  it('キャンセルならメッセージなしでログイン画面へ遷移する', async () => {
    renderAt('/sso/callback?error=access_denied&state=s')
    expect(
      await screen.findByRole('button', { name: 'SSOでログイン' }),
    ).toBeInTheDocument()
    expect(window.location.pathname).toBe('/login')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('link_required なら連携画面へ遷移する', async () => {
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { status: 'link_required', email: 'a@example.com' },
      headers: new Headers(),
    })
    renderAt('/sso/callback?code=c&state=s')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/sso/link')
    })
  })

  it('callback画面は履歴に残さない', async () => {
    window.history.replaceState(null, '', '/signup')
    window.history.pushState(null, '', '/sso/callback?error=access_denied')
    const lengthBefore = window.history.length
    renderAt('/sso/callback?error=access_denied')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(window.history.length).toBe(lengthBefore)
  })

  describe('本人確認から戻ったとき', () => {
    beforeEach(() => {
      useAuthStore.setState({
        user: {
          id: '00000000-0000-4000-8000-000000000001',
          email: 'a@example.com',
          displayName: 'Alice',
        },
      })
      vi.mocked(getAccount).mockResolvedValue({
        status: 200,
        data: {
          id: '00000000-0000-4000-8000-000000000001',
          email: 'a@example.com',
          displayName: 'Alice',
          hasPassword: false,
          identities: [],
          twoFactor: { enabled: false },
          sessionIssuedVia: 'sso',
        },
        headers: new Headers(),
      })
      window.sessionStorage.setItem('reauth.purpose', 'reauth')
      window.sessionStorage.setItem('reauth.operation', 'withdrawal')
    })

    afterEach(() => {
      useAuthStore.setState({ user: null })
      window.sessionStorage.clear()
    })

    it('エラーならアカウント設定画面でエラーを表示し、遷移時の状態からは消す', async () => {
      vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
        status: 400,
        data: {
          code: 'VALIDATION_ERROR',
          message: 'x',
          details: [{ field: '', code: 'REAUTH_STALE', message: 'x' }],
        },
        headers: new Headers(),
      } as never)
      const router = renderAt('/sso/callback?code=c&state=s')
      expect(await screen.findByRole('alert')).toHaveTextContent(
        'IdPでログインし直したことを確認できませんでした。もう一度お試しください。',
      )
      expect(window.location.pathname).toBe('/settings/account')
      // 再読み込みでメッセージを出さないよう、履歴の状態には残さない
      await waitFor(() => {
        expect(router.state.location.state.reauthError).toBeUndefined()
      })
      expect(screen.getByRole('alert')).toBeInTheDocument()
    })

    it('成功したら操作の種類を渡してアカウント設定画面へ遷移し、遷移時の状態からは消す', async () => {
      vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
        status: 200,
        data: { status: 'reauthenticated' },
        headers: new Headers(),
      })
      const router = renderAt('/sso/callback?code=c&state=s')
      // 渡した操作（退会）のダイアログを、本人確認を挟まずに開く
      expect(
        await screen.findByRole('heading', { name: '退会しますか？' }),
      ).toBeInTheDocument()
      expect(window.location.pathname).toBe('/settings/account')
      // 再読み込みで操作のダイアログを開き直さないよう、履歴の状態には残さない
      await waitFor(() => {
        expect(router.state.location.state.reauthOperation).toBeUndefined()
      })
    })

    it('callback画面は履歴に残さない', async () => {
      window.history.replaceState(null, '', '/settings/account')
      window.history.pushState(null, '', '/sso/callback?error=access_denied')
      const lengthBefore = window.history.length
      renderAt('/sso/callback?error=access_denied')
      await waitFor(() => {
        expect(window.location.pathname).toBe('/settings/account')
      })
      expect(window.history.length).toBe(lengthBefore)
    })
  })

  describe('連携画面', () => {
    beforeEach(() => {
      vi.mocked(getCurrentSSOLink).mockResolvedValue({
        status: 200,
        data: { email: 'a@example.com', twoFactorEnabled: false },
        headers: new Headers(),
      })
    })

    it('連携に成功したらカレンダーへ遷移し、連携画面を履歴に残さない', async () => {
      vi.mocked(completeSSOLink).mockResolvedValueOnce({
        status: 200,
        data: {
          id: '00000000-0000-4000-8000-000000000001',
          email: 'a@example.com',
          displayName: 'Alice',
        },
        headers: new Headers(),
      })
      window.history.replaceState(null, '', '/login')
      window.history.pushState(null, '', '/sso/link')
      const lengthBefore = window.history.length
      renderAt('/sso/link')
      fireEvent.change(await screen.findByLabelText('パスワード'), {
        target: { value: 'Password1!' },
      })
      fireEvent.click(screen.getByRole('button', { name: '連携してログイン' }))
      await waitFor(() => {
        expect(window.location.pathname).toBe('/')
      })
      expect(window.history.length).toBe(lengthBefore)
    })

    it('キャンセルしたらログイン画面へ遷移する', async () => {
      vi.mocked(cancelSSOLink).mockResolvedValueOnce({
        status: 204,
        data: undefined,
        headers: new Headers(),
      } as never)
      renderAt('/sso/link')
      fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))
      await waitFor(() => {
        expect(window.location.pathname).toBe('/login')
      })
    })
  })
})
