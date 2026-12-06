import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeSSOAuthorization } from '../api/generated'
import { routeTree } from '../routeTree.gen'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return { ...actual, completeSSOAuthorization: vi.fn() }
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
})
