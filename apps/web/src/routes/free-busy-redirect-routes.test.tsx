import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  completeSSOAuthorization,
  completeTwoFactorLogin,
  createSSOAuthorization,
  getAccount,
  getFreeBusy,
  getMe,
  login,
  signup,
} from '../api/generated'
import { redirectTo } from '../lib/redirect'
import { routeTree } from '../routeTree.gen'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return {
    ...actual,
    login: vi.fn(),
    signup: vi.fn(),
    getMe: vi.fn(),
    getFreeBusy: vi.fn(),
    getAccount: vi.fn(),
    createSSOAuthorization: vi.fn(),
    completeSSOAuthorization: vi.fn(),
    completeTwoFactorLogin: vi.fn(),
  }
})

vi.mock('../lib/redirect', () => ({ redirectTo: vi.fn() }))

const SSO_REDIRECT_KEY = 'sso.redirect'
const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'a@example.com',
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
  return router
}

function redirectParam() {
  return new URLSearchParams(window.location.search).get('redirect')
}

async function submitLogin() {
  fireEvent.change(await screen.findByLabelText(/メールアドレス/), {
    target: { value: 'a@example.com' },
  })
  fireEvent.change(screen.getByLabelText(/パスワード/), {
    target: { value: 'password123' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
}

async function submitTwoFactorCode() {
  fireEvent.change(await screen.findByLabelText('認証コード'), {
    target: { value: '123456' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'ログイン' }))
}

async function submitSignup() {
  fireEvent.change(await screen.findByLabelText(/メールアドレス/), {
    target: { value: 'a@example.com' },
  })
  fireEvent.change(screen.getByLabelText(/パスワード/), {
    target: { value: 'password123' },
  })
  fireEvent.click(screen.getByRole('button', { name: '登録' }))
}

beforeEach(() => {
  // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  // 遷移先の閲覧画面・カレンダー画面の取得は、このテストでは確かめない
  vi.mocked(getFreeBusy).mockReturnValue(new Promise(() => {}))
  vi.mocked(getMe).mockResolvedValue({
    status: 200,
    data: user,
    headers: new Headers(),
  })
})

afterEach(() => {
  vi.resetAllMocks()
  useAuthStore.setState({ user: null })
  window.sessionStorage.clear()
  window.history.replaceState(null, '', '/')
})

describe('ログイン画面の redirect', () => {
  beforeEach(() => {
    vi.mocked(login).mockResolvedValue({
      status: 200,
      data: { status: 'logged_in', ...user },
      headers: new Headers(),
    })
  })

  it('ログインに成功したら redirect のパスへ遷移する', async () => {
    renderAt('/login?redirect=%2Ffree-busy%2Ftok_123')
    await submitLogin()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/free-busy/tok_123')
    })
  })

  it('redirect が空き時間の閲覧画面のパスでなければ、カレンダー画面へ遷移する', async () => {
    renderAt('/login?redirect=%2Ffree-busy%2F..%2Fsettings%2Faccount')
    await submitLogin()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/')
    })
  })

  it('ログインに失敗したら redirect をURLに残す', async () => {
    vi.mocked(login).mockResolvedValueOnce({
      status: 401,
      data: { code: 'UNAUTHORIZED', message: 'unauthorized' },
      headers: new Headers(),
    } as never)
    renderAt('/login?redirect=%2Ffree-busy%2Ftok_123')
    await submitLogin()
    await waitFor(() => {
      expect(login).toHaveBeenCalled()
    })
    expect(window.location.pathname).toBe('/login')
    expect(redirectParam()).toBe('/free-busy/tok_123')
  })

  it('サインアップ画面へのリンクに redirect を引き継ぐ', async () => {
    renderAt('/login?redirect=%2Ffree-busy%2Ftok_123')
    const link = await screen.findByRole('link', {
      name: 'アカウントをお持ちでない方はこちら',
    })
    expect(link).toHaveAttribute(
      'href',
      '/signup?redirect=%2Ffree-busy%2Ftok_123',
    )
  })

  it('redirect が従わない値なら、サインアップ画面へのリンクに引き継がない', async () => {
    renderAt('/login?redirect=https%3A%2F%2Fexample.com')
    const link = await screen.findByRole('link', {
      name: 'アカウントをお持ちでない方はこちら',
    })
    expect(link).toHaveAttribute('href', '/signup')
  })

  it('SSOでログインを選ぶと、redirect を sessionStorage に保存してからIdPへ遷移する', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { authorizationUrl: 'https://idp.example.com/authorize' },
      headers: new Headers(),
    })
    renderAt('/login?redirect=%2Ffree-busy%2Ftok_123')
    fireEvent.click(
      await screen.findByRole('button', { name: 'SSOでログイン' }),
    )
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalled()
    })
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBe(
      '/free-busy/tok_123',
    )
  })

  it('redirect なしでSSOでログインを選ぶと、残っていたパスを削除する', async () => {
    window.sessionStorage.setItem(SSO_REDIRECT_KEY, '/free-busy/old')
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { authorizationUrl: 'https://idp.example.com/authorize' },
      headers: new Headers(),
    })
    renderAt('/login')
    fireEvent.click(
      await screen.findByRole('button', { name: 'SSOでログイン' }),
    )
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalled()
    })
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBeNull()
  })
})

describe('認証コード入力画面の redirect', () => {
  it('2段階目に進むとき、redirect 付きで認証コード入力画面へ遷移する', async () => {
    vi.mocked(login).mockResolvedValueOnce({
      status: 200,
      data: { status: 'two_factor_required' },
      headers: new Headers(),
    } as never)
    renderAt('/login?redirect=%2Ffree-busy%2Ftok_123')
    await submitLogin()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/login/two-factor')
    })
    expect(redirectParam()).toBe('/free-busy/tok_123')
  })

  it('redirect が従わない値なら、認証コード入力画面に引き継がない', async () => {
    vi.mocked(login).mockResolvedValueOnce({
      status: 200,
      data: { status: 'two_factor_required' },
      headers: new Headers(),
    } as never)
    renderAt('/login?redirect=%2Fsettings%2Faccount')
    await submitLogin()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/login/two-factor')
    })
    expect(window.location.search).toBe('')
  })

  it('2段階目でログインに成功したら redirect のパスへ遷移する', async () => {
    vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce({
      status: 200,
      data: user,
      headers: new Headers(),
    } as never)
    renderAt('/login/two-factor?redirect=%2Ffree-busy%2Ftok_123')
    await submitTwoFactorCode()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/free-busy/tok_123')
    })
  })

  it('redirect が従わない値なら、2段階目の成功後にカレンダー画面へ遷移する', async () => {
    vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce({
      status: 200,
      data: user,
      headers: new Headers(),
    } as never)
    renderAt('/login/two-factor?redirect=https%3A%2F%2Fexample.com')
    await submitTwoFactorCode()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/')
    })
  })

  it('2段階目の待ちが期限切れなら、redirect 付きのログイン画面でお知らせを表示する', async () => {
    vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce({
      status: 410,
      data: { code: 'GONE', message: 'gone' },
      headers: new Headers(),
    } as never)
    renderAt('/login/two-factor?redirect=%2Ffree-busy%2Ftok_123')
    await submitTwoFactorCode()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'ログインの有効期限が切れました。',
    )
    expect(window.location.pathname).toBe('/login')
    expect(redirectParam()).toBe('/free-busy/tok_123')
  })

  it('「ログイン画面へ戻る」リンクに redirect を引き継ぐ', async () => {
    renderAt('/login/two-factor?redirect=%2Ffree-busy%2Ftok_123')
    expect(
      await screen.findByRole('link', { name: 'ログイン画面へ戻る' }),
    ).toHaveAttribute('href', '/login?redirect=%2Ffree-busy%2Ftok_123')
  })

  it('redirect が従わない値なら、「ログイン画面へ戻る」リンクに引き継がない', async () => {
    renderAt('/login/two-factor?redirect=%2F%2Fexample.com')
    expect(
      await screen.findByRole('link', { name: 'ログイン画面へ戻る' }),
    ).toHaveAttribute('href', '/login')
  })
})

describe('サインアップ画面の redirect', () => {
  beforeEach(() => {
    vi.mocked(signup).mockResolvedValue({
      status: 201,
      data: user,
      headers: new Headers(),
    } as never)
  })

  it('登録に成功したら redirect のパスへ遷移する', async () => {
    renderAt('/signup?redirect=%2Ffree-busy%2Ftok_123')
    await submitSignup()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/free-busy/tok_123')
    })
  })

  it('redirect が従わない値なら、登録後にカレンダー画面へ遷移する', async () => {
    renderAt('/signup?redirect=%2F%2Fexample.com')
    await submitSignup()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/')
    })
  })

  it('ログイン画面へのリンクに redirect を引き継ぐ', async () => {
    renderAt('/signup?redirect=%2Ffree-busy%2Ftok_123')
    const link = await screen.findByRole('link', {
      name: 'アカウントをお持ちの方はこちら',
    })
    expect(link).toHaveAttribute(
      'href',
      '/login?redirect=%2Ffree-busy%2Ftok_123',
    )
  })

  it('redirect が従わない値なら、ログイン画面へのリンクに引き継がない', async () => {
    renderAt('/signup?redirect=%2Fsettings%2Faccount')
    const link = await screen.findByRole('link', {
      name: 'アカウントをお持ちの方はこちら',
    })
    expect(link).toHaveAttribute('href', '/login')
  })

  it('SSOでログインを選ぶと、redirect を sessionStorage に保存する', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { authorizationUrl: 'https://idp.example.com/authorize' },
      headers: new Headers(),
    })
    renderAt('/signup?redirect=%2Ffree-busy%2Ftok_123')
    fireEvent.click(
      await screen.findByRole('button', { name: 'SSOでログイン' }),
    )
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalled()
    })
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBe(
      '/free-busy/tok_123',
    )
  })
})

describe('SSOのcallbackでの保存したパス', () => {
  beforeEach(() => {
    window.sessionStorage.setItem(SSO_REDIRECT_KEY, '/free-busy/tok_123')
  })

  it.each(['logged_in', 'registered'] as const)(
    '%s なら保存したパスへ遷移し、パスを削除する',
    async (status) => {
      vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
        status: 200,
        data: { status },
        headers: new Headers(),
      } as never)
      renderAt('/sso/callback?code=c&state=s')
      await waitFor(() => {
        expect(window.location.pathname).toBe('/free-busy/tok_123')
      })
      expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBeNull()
    },
  )

  it('IdPでキャンセルしたら、redirect 付きでログイン画面へ遷移する', async () => {
    renderAt('/sso/callback?error=access_denied&state=s')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(redirectParam()).toBe('/free-busy/tok_123')
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBeNull()
  })

  it('IdPがエラーを返したら、redirect 付きのログイン画面でエラーを表示する', async () => {
    const router = renderAt('/sso/callback?error=server_error&state=s')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'SSOでのログインに失敗しました。もう一度お試しください。',
    )
    expect(window.location.pathname).toBe('/login')
    // 遷移時の状態からエラーを消す置き換えでも redirect を残す
    await waitFor(() => {
      expect(router.state.location.state.ssoError).toBeUndefined()
    })
    expect(redirectParam()).toBe('/free-busy/tok_123')
  })

  it('コールバックAPIがエラーを返したら、redirect 付きでログイン画面へ遷移する', async () => {
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
      status: 500,
      data: { code: 'INTERNAL_ERROR', message: 'internal error' },
      headers: new Headers(),
    } as never)
    renderAt('/sso/callback?code=c&state=s')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(window.location.pathname).toBe('/login')
    expect(redirectParam()).toBe('/free-busy/tok_123')
  })

  it('link_required なら保存したパスを使わずに連携画面へ遷移し、パスを削除する', async () => {
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { status: 'link_required', email: 'a@example.com' },
      headers: new Headers(),
    })
    renderAt('/sso/callback?code=c&state=s')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/sso/link')
    })
    expect(window.location.search).toBe('')
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBeNull()
  })

  it('本人確認を始めていたら、サーバーが logged_in を返しても保存したパスを使わずに削除する', async () => {
    useAuthStore.setState({ user })
    window.sessionStorage.setItem('reauth.purpose', 'reauth')
    window.sessionStorage.setItem('reauth.operation', 'withdrawal')
    vi.mocked(getAccount).mockReturnValue(new Promise(() => {}))
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { status: 'logged_in' },
      headers: new Headers(),
    } as never)
    renderAt('/sso/callback?code=c&state=s')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/')
    })
    expect(window.sessionStorage.getItem(SSO_REDIRECT_KEY)).toBeNull()
  })
})
