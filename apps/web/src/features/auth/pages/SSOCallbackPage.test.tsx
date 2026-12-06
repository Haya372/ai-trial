import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeSSOAuthorization, getMe } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import SSOCallbackPage from './SSOCallbackPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, completeSSOAuthorization: vi.fn(), getMe: vi.fn() }
})

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'a@example.com',
  displayName: 'Alice',
}

function renderPage(onDone = vi.fn(), queryClient = new QueryClient()) {
  render(<SSOCallbackPage onDone={onDone} />, {
    reactStrictMode: true,
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
  return onDone
}

function openCallback(query: string) {
  window.history.replaceState(null, '', `/sso/callback${query}`)
}

function callbackResponse(status: number, data: unknown) {
  return { status, data, headers: new Headers() } as never
}

beforeEach(() => {
  useAuthStore.getState().clearUser()
})

afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('SSOCallbackPage', () => {
  it('「ログインしています…」を表示する', () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockReturnValueOnce(
      new Promise(() => {}),
    )
    renderPage()
    expect(screen.getByText('ログインしています…')).toBeInTheDocument()
  })

  it('クエリを読み取ったらURLから消し、2回実行されても送信は1回だけ行う', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
      callbackResponse(200, {
        status: 'link_required',
        email: 'a@example.com',
      }),
    )
    const onDone = renderPage()
    expect(window.location.search).toBe('')
    expect(window.location.pathname).toBe('/sso/callback')
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ to: 'link' }))
    expect(completeSSOAuthorization).toHaveBeenCalledTimes(1)
    expect(completeSSOAuthorization).toHaveBeenCalledWith('mock', {
      code: 'c',
      state: 's',
    })
    expect(onDone).toHaveBeenCalledTimes(1)
  })

  it('クエリがなければ送信せずにメッセージなしでログイン画面へ遷移する', async () => {
    openCallback('')
    const onDone = renderPage()
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ to: 'login' }))
    expect(completeSSOAuthorization).not.toHaveBeenCalled()
  })

  it('access_denied なら送信せずにメッセージなしでログイン画面へ遷移する', async () => {
    openCallback('?error=access_denied&state=s')
    const onDone = renderPage()
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ to: 'login' }))
    expect(completeSSOAuthorization).not.toHaveBeenCalled()
    expect(window.location.search).toBe('')
  })

  it('それ以外の error なら送信せずに失敗のメッセージ付きでログイン画面へ遷移する', async () => {
    openCallback('?error=server_error&state=s')
    const onDone = renderPage()
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({ to: 'login', ssoError: 'failed' }),
    )
    expect(completeSSOAuthorization).not.toHaveBeenCalled()
  })

  it.each(['logged_in', 'registered'])(
    '%s ならユーザーを取得してストアに保存し、カレンダーへ遷移する',
    async (status) => {
      openCallback('?code=c&state=s')
      vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
        callbackResponse(200, { status }),
      )
      vi.mocked(getMe).mockResolvedValueOnce({
        status: 200,
        data: user,
        headers: new Headers(),
      })
      const queryClient = new QueryClient()
      queryClient.setQueryData(['auth', 'me'], null)
      const onDone = renderPage(vi.fn(), queryClient)
      await waitFor(() =>
        expect(onDone).toHaveBeenCalledWith({ to: 'calendar' }),
      )
      expect(useAuthStore.getState().user).toEqual(user)
      // 未ログインのときに取得したクエリを残さない（パスワードでのログインと同じ）
      expect(queryClient.getQueryCache().getAll()).toHaveLength(0)
    },
  )

  it('ユーザーの取得に失敗したら失敗のメッセージ付きでログイン画面へ遷移する', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
      callbackResponse(200, { status: 'logged_in' }),
    )
    vi.mocked(getMe).mockResolvedValueOnce(
      callbackResponse(500, { code: 'INTERNAL_ERROR', message: 'x' }),
    )
    const onDone = renderPage()
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({ to: 'login', ssoError: 'failed' }),
    )
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('ユーザーの取得で通信に失敗したら失敗のメッセージ付きでログイン画面へ遷移する', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
      callbackResponse(200, { status: 'logged_in' }),
    )
    vi.mocked(getMe).mockRejectedValueOnce(new TypeError('Failed to fetch'))
    const onDone = renderPage()
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({ to: 'login', ssoError: 'failed' }),
    )
  })

  it('link_required なら連携画面へ遷移する', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
      callbackResponse(200, {
        status: 'link_required',
        email: 'a@example.com',
      }),
    )
    const onDone = renderPage()
    await waitFor(() => expect(onDone).toHaveBeenCalledWith({ to: 'link' }))
    expect(getMe).not.toHaveBeenCalled()
  })

  it('エラー応答ならエラーの種類を付けてログイン画面へ遷移する', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockResolvedValueOnce(
      callbackResponse(400, {
        code: 'VALIDATION_ERROR',
        message: 'x',
        details: [{ field: 'state', code: 'SSO_STATE_INVALID', message: 'x' }],
      }),
    )
    const onDone = renderPage()
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({
        to: 'login',
        ssoError: 'stateInvalid',
      }),
    )
  })

  it('通信に失敗したら失敗のメッセージ付きでログイン画面へ遷移する', async () => {
    openCallback('?code=c&state=s')
    vi.mocked(completeSSOAuthorization).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    )
    const onDone = renderPage()
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({ to: 'login', ssoError: 'failed' }),
    )
  })
})
