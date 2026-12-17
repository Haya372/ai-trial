import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactElement, ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createSSOAuthorization } from '../../../api/generated'
import { redirectTo } from '../../../lib/redirect'
import LoginPage from './LoginPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, login: vi.fn(), createSSOAuthorization: vi.fn() }
})

vi.mock('../../../lib/redirect', () => ({ redirectTo: vi.fn() }))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ to, children }: { to: string; children: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
  }
})

function renderPage(ui: ReactElement) {
  const queryClient = new QueryClient()
  return render(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
}

function ssoButton() {
  return screen.getByRole('button', { name: 'SSOでログイン' })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => {
    resolve = r
  })
  return { promise, resolve }
}

afterEach(() => {
  vi.clearAllMocks()
})

describe('LoginPage SSO', () => {
  it('フォームの下に区切り線「または」と「SSOでログイン」ボタンを表示する', () => {
    renderPage(<LoginPage />)
    expect(screen.getByText('または')).toBeInTheDocument()
    expect(ssoButton()).toBeEnabled()
  })

  it('クリックすると認可リクエストを作成し、ボタンを無効にして「IdPへ移動しています…」を表示する', async () => {
    const pending = deferred<never>()
    vi.mocked(createSSOAuthorization).mockReturnValueOnce(pending.promise)
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    const button = await screen.findByRole('button', {
      name: /IdPへ移動しています…/,
    })
    expect(button).toBeDisabled()
    expect(createSSOAuthorization).toHaveBeenCalledWith('mock')
  })

  it('認可リクエストの作成を要求する前に、本人確認の用途と操作の種類を削除する', async () => {
    window.sessionStorage.setItem('reauth.purpose', 'reauth')
    window.sessionStorage.setItem('reauth.operation', 'withdrawal')
    const pending = deferred<never>()
    let storedAtRequest: (string | null)[] = []
    vi.mocked(createSSOAuthorization).mockImplementationOnce(() => {
      storedAtRequest = [
        window.sessionStorage.getItem('reauth.purpose'),
        window.sessionStorage.getItem('reauth.operation'),
      ]
      return pending.promise
    })
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    await waitFor(() => expect(createSSOAuthorization).toHaveBeenCalled())
    expect(storedAtRequest).toEqual([null, null])
  })

  it('成功したら認可エンドポイントのURLへ遷移し、ボタンは無効のままにする', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { authorizationUrl: 'https://idp.example.com/authorize?x=1' },
      headers: new Headers(),
    })
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith(
        'https://idp.example.com/authorize?x=1',
      )
    })
    expect(
      screen.getByRole('button', { name: /IdPへ移動しています…/ }),
    ).toBeDisabled()
  })

  it.each([
    [502, { code: 'IDP_ERROR', message: 'x' }],
    [500, { code: 'INTERNAL_ERROR', message: 'x' }],
  ])(
    '%i ならボタンを戻し、開始できなかったことを表示する',
    async (status, data) => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
        status,
        data,
        headers: new Headers(),
      } as never)
      renderPage(<LoginPage />)
      fireEvent.click(ssoButton())
      expect(await screen.findByRole('alert')).toHaveTextContent(
        'SSOでのログインを開始できませんでした。もう一度お試しください。',
      )
      expect(ssoButton()).toBeEnabled()
      expect(redirectTo).not.toHaveBeenCalled()
    },
  )

  it('通信に失敗したらボタンを戻し、開始できなかったことを表示する', async () => {
    vi.mocked(createSSOAuthorization).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    )
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'SSOでのログインを開始できませんでした。もう一度お試しください。',
    )
    expect(ssoButton()).toBeEnabled()
  })

  it('429 ならしばらくしてから試すよう表示する', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 429,
      data: { code: 'TOO_MANY_REQUESTS', message: 'x' },
      headers: new Headers(),
    } as never)
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'SSOでのログインを開始できませんでした。しばらくしてからもう一度お試しください。',
    )
    expect(ssoButton()).toBeEnabled()
  })

  it('開始に失敗してもログインフォームの入力値を保持する', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 502,
      data: { code: 'IDP_ERROR', message: 'x' },
      headers: new Headers(),
    } as never)
    renderPage(<LoginPage />)
    fireEvent.change(screen.getByLabelText(/メールアドレス/), {
      target: { value: 'test@example.com' },
    })
    fireEvent.click(ssoButton())
    await screen.findByRole('alert')
    expect(screen.getByLabelText(/メールアドレス/)).toHaveValue(
      'test@example.com',
    )
  })

  it('もう一度クリックしたら前のエラー表示を消す', async () => {
    vi.mocked(createSSOAuthorization)
      .mockResolvedValueOnce({
        status: 502,
        data: { code: 'IDP_ERROR', message: 'x' },
        headers: new Headers(),
      } as never)
      .mockReturnValueOnce(deferred<never>().promise)
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    await screen.findByRole('alert')
    fireEvent.click(ssoButton())
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })
  })

  it('bfcacheから戻ったらボタンを有効に戻す', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce({
      status: 200,
      data: { authorizationUrl: 'https://idp.example.com/authorize' },
      headers: new Headers(),
    })
    renderPage(<LoginPage />)
    fireEvent.click(ssoButton())
    await waitFor(() => expect(redirectTo).toHaveBeenCalled())
    act(() => {
      const event = new Event('pageshow') as PageTransitionEvent
      Object.defineProperty(event, 'persisted', { value: true })
      window.dispatchEvent(event)
    })
    expect(ssoButton()).toBeEnabled()
  })

  it('遷移時に渡されたSSOのエラーをフォームの上に表示する', () => {
    renderPage(<LoginPage initialSSOError="stateInvalid" />)
    expect(screen.getByRole('alert')).toHaveTextContent(
      'SSOでのログインの有効期限が切れました。もう一度お試しください。',
    )
  })

  it.each([
    ['failed', 'SSOでのログインに失敗しました。もう一度お試しください。'],
    [
      'emailUnverified',
      'IdPでメールアドレスが確認されていないため、SSOでログインできません。',
    ],
    [
      'emailAnotherMethod',
      'このメールアドレスのアカウントには、別の方法でログインしてください。',
    ],
  ] as const)('SSOのエラー %s の文言を表示する', (kind, message) => {
    renderPage(<LoginPage initialSSOError={kind} />)
    expect(screen.getByRole('alert')).toHaveTextContent(message)
  })

  it('SSOのエラーがなければエラーを表示しない', () => {
    renderPage(<LoginPage />)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
