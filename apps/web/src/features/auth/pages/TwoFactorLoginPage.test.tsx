import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18n from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeTwoFactorLogin } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import TwoFactorLoginPage from './TwoFactorLoginPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, completeTwoFactorLogin: vi.fn() }
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ to, children }: { to: string; children: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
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

const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'alice@example.com',
  displayName: 'Alice',
}

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage(queryClient = new QueryClient()) {
  const onSuccess = vi.fn()
  const onExpired = vi.fn()
  const { unmount } = render(
    <TwoFactorLoginPage onSuccess={onSuccess} onExpired={onExpired} />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          {children}
        </QueryClientProvider>
      ),
    },
  )
  return { onSuccess, onExpired, unmount }
}

function codeInput() {
  return screen.getByLabelText(
    /認証コード|リカバリーコード/,
  ) as HTMLInputElement
}

function submitButton() {
  return screen.getByRole('button', { name: 'ログイン' })
}

function submitWithCode(code: string) {
  fireEvent.change(codeInput(), { target: { value: code } })
  fireEvent.click(submitButton())
}

beforeEach(() => {
  useAuthStore.getState().clearUser()
})

afterEach(() => {
  vi.clearAllMocks()
})

describe('TwoFactorLoginPage', () => {
  describe('初期表示', () => {
    it('見出し・本文（認証アプリ）・認証コード入力欄・ログインボタン・切り替えリンク・戻るリンクを表示する', () => {
      renderPage()
      expect(
        screen.getByRole('heading', { name: '認証コードの入力' }),
      ).toBeInTheDocument()
      expect(
        screen.getByText(
          '認証アプリに表示されている6桁のコードを入力してください。',
        ),
      ).toBeInTheDocument()
      expect(screen.getByLabelText('認証コード')).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: 'ログイン' }),
      ).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: 'リカバリーコードを使う' }),
      ).toBeInTheDocument()
      expect(
        screen.getByRole('link', { name: 'ログイン画面へ戻る' }),
      ).toHaveAttribute('href', '/login')
    })

    it('認証コード入力欄は inputMode=numeric・autoComplete=one-time-code を持つ', () => {
      renderPage()
      const input = screen.getByLabelText('認証コード')
      expect(input).toHaveAttribute('inputmode', 'numeric')
      expect(input).toHaveAttribute('autocomplete', 'one-time-code')
    })
  })

  describe('認証アプリ / リカバリーコードの切り替え', () => {
    it('「リカバリーコードを使う」をクリックすると本文・ラベルが変わり入力値を消す', async () => {
      renderPage()
      fireEvent.change(screen.getByLabelText('認証コード'), {
        target: { value: '123456' },
      })
      fireEvent.click(
        screen.getByRole('button', { name: 'リカバリーコードを使う' }),
      )
      expect(
        screen.getByText('控えておいたリカバリーコードを1つ入力してください。'),
      ).toBeInTheDocument()
      expect(screen.getByLabelText('リカバリーコード')).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: '認証アプリのコードを使う' }),
      ).toBeInTheDocument()
      expect(
        (screen.getByLabelText('リカバリーコード') as HTMLInputElement).value,
      ).toBe('')
    })

    it('「認証アプリのコードを使う」をクリックすると元の表示に戻り入力値を消す', async () => {
      renderPage()
      fireEvent.change(screen.getByLabelText('認証コード'), {
        target: { value: '123456' },
      })
      fireEvent.click(
        screen.getByRole('button', { name: 'リカバリーコードを使う' }),
      )
      fireEvent.change(screen.getByLabelText('リカバリーコード'), {
        target: { value: 'abc123' },
      })
      fireEvent.click(
        screen.getByRole('button', { name: '認証アプリのコードを使う' }),
      )
      expect(
        screen.getByText(
          '認証アプリに表示されている6桁のコードを入力してください。',
        ),
      ).toBeInTheDocument()
      expect(screen.getByLabelText('認証コード')).toBeInTheDocument()
      expect(
        (screen.getByLabelText('認証コード') as HTMLInputElement).value,
      ).toBe('')
    })

    it('切り替えでサーバーエラーも消える', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submitWithCode('123456')
      await screen.findByText('コードが正しくありません')
      fireEvent.click(
        screen.getByRole('button', { name: 'リカバリーコードを使う' }),
      )
      expect(
        screen.queryByText('コードが正しくありません'),
      ).not.toBeInTheDocument()
    })
  })

  describe('認証アプリのコード - バリデーション', () => {
    it('空のまま送信すると送らず「6桁の数字を入力してください」を表示する', async () => {
      renderPage()
      fireEvent.click(submitButton())
      expect(
        await screen.findByText('6桁の数字を入力してください'),
      ).toBeInTheDocument()
      expect(completeTwoFactorLogin).not.toHaveBeenCalled()
    })

    it.each(['12345', 'abcdef', '1234567'])(
      '形式不正（%s）は送らず「6桁の数字を入力してください」を表示する',
      async (code) => {
        renderPage()
        submitWithCode(code)
        expect(
          await screen.findByText('6桁の数字を入力してください'),
        ).toBeInTheDocument()
        expect(completeTwoFactorLogin).not.toHaveBeenCalled()
      },
    )

    it('前後の空白を除いて送る', async () => {
      const { onSuccess } = renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user }),
      )
      submitWithCode(' 123456 ')
      await waitFor(() => expect(onSuccess).toHaveBeenCalledTimes(1))
      expect(completeTwoFactorLogin).toHaveBeenCalledWith({ code: '123456' })
    })
  })

  describe('リカバリーコード - バリデーション', () => {
    beforeEach(() => {
      renderPage()
      fireEvent.click(
        screen.getByRole('button', { name: 'リカバリーコードを使う' }),
      )
    })

    it('空のまま送信すると送らず「リカバリーコードを入力してください」を表示する', async () => {
      fireEvent.click(submitButton())
      expect(
        await screen.findByText('リカバリーコードを入力してください'),
      ).toBeInTheDocument()
      expect(completeTwoFactorLogin).not.toHaveBeenCalled()
    })

    it('recoveryCode で送る', async () => {
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user }),
      )
      fireEvent.change(screen.getByLabelText('リカバリーコード'), {
        target: { value: 'ab1cd2ef3g' },
      })
      fireEvent.click(submitButton())
      await waitFor(() => {
        expect(completeTwoFactorLogin).toHaveBeenCalledWith({
          recoveryCode: 'ab1cd2ef3g',
        })
      })
    })

    it('前後の空白を除いて送る', async () => {
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user }),
      )
      fireEvent.change(screen.getByLabelText('リカバリーコード'), {
        target: { value: '  ab1cd2ef3g  ' },
      })
      fireEvent.click(submitButton())
      await waitFor(() => {
        expect(completeTwoFactorLogin).toHaveBeenCalledWith({
          recoveryCode: 'ab1cd2ef3g',
        })
      })
    })
  })

  describe('送信結果', () => {
    it('成功（200）したらストアにユーザーを入れて onSuccess を呼ぶ', async () => {
      const queryClient = new QueryClient()
      queryClient.setQueryData(['stale'], 1)
      const { onSuccess } = renderPage(queryClient)
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user }),
      )
      submitWithCode('123456')
      await waitFor(() => expect(onSuccess).toHaveBeenCalledTimes(1))
      expect(useAuthStore.getState().user).toEqual(user)
      expect(queryClient.getQueryData(['stale'])).toBeUndefined()
      expect(mockToastSuccess).not.toHaveBeenCalled()
    })

    it('成功（200, recoveryCodeRemaining > 0）でトーストを表示する', async () => {
      const { onSuccess } = renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user, recoveryCodeRemaining: 3 }),
      )
      submitWithCode('123456')
      await waitFor(() => expect(onSuccess).toHaveBeenCalledTimes(1))
      expect(mockToastSuccess).toHaveBeenCalledWith(
        expect.stringContaining('3'),
      )
    })

    it('成功（200, recoveryCodeRemaining = 0）で再発行を促すトーストを表示する', async () => {
      const { onSuccess } = renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(200, { ...user, recoveryCodeRemaining: 0 }),
      )
      submitWithCode('123456')
      await waitFor(() => expect(onSuccess).toHaveBeenCalledTimes(1))
      expect(mockToastSuccess).toHaveBeenCalledWith(
        expect.stringContaining('再発行'),
      )
    })

    it('401 では「コードが正しくありません」を表示して入力値を消す', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submitWithCode('123456')
      expect(
        await screen.findByText('コードが正しくありません'),
      ).toBeInTheDocument()
      expect(codeInput().value).toBe('')
    })

    it('500 では「通信に失敗しました」を表示して入力値を保持する', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: 'x' }),
      )
      submitWithCode('123456')
      expect(
        await screen.findByText('通信に失敗しました。もう一度お試しください。'),
      ).toBeInTheDocument()
      expect(codeInput().value).toBe('123456')
    })

    it('通信に失敗したら「通信に失敗しました」を表示して入力値を保持する', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockRejectedValueOnce(
        new TypeError('network'),
      )
      submitWithCode('123456')
      expect(
        await screen.findByText('通信に失敗しました。もう一度お試しください。'),
      ).toBeInTheDocument()
      expect(codeInput().value).toBe('123456')
    })

    it('入力でサーバーエラーが消える', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submitWithCode('123456')
      await screen.findByText('コードが正しくありません')
      fireEvent.change(codeInput(), { target: { value: '1' } })
      await waitFor(() => {
        expect(
          screen.queryByText('コードが正しくありません'),
        ).not.toBeInTheDocument()
      })
    })

    it('410 では onExpired を呼ぶ', async () => {
      const { onExpired } = renderPage()
      vi.mocked(completeTwoFactorLogin).mockResolvedValueOnce(
        response(410, { code: 'GONE', message: 'x' }),
      )
      submitWithCode('123456')
      await waitFor(() => expect(onExpired).toHaveBeenCalledTimes(1))
    })
  })

  describe('送信中', () => {
    // 「ログイン画面へ戻る」・ブラウザの戻るで、応答を待たずに画面を離れた場合
    it('画面を離れた後に 200 が返っても、ストア・トースト・onSuccess を触らない', async () => {
      const { onSuccess, unmount } = renderPage()
      let resolve: (value: unknown) => void = () => {}
      vi.mocked(completeTwoFactorLogin).mockReturnValueOnce(
        new Promise((r) => {
          resolve = r
        }) as never,
      )
      submitWithCode('123456')
      await waitFor(() => expect(completeTwoFactorLogin).toHaveBeenCalled())
      unmount()
      await act(async () => {
        resolve(response(200, { ...user, recoveryCodeRemaining: 3 }))
      })
      expect(onSuccess).not.toHaveBeenCalled()
      expect(useAuthStore.getState().user).toBeNull()
      expect(mockToastSuccess).not.toHaveBeenCalled()
    })

    it('画面を離れた後に 410 が返っても、onExpired を呼ばない', async () => {
      const { onExpired, unmount } = renderPage()
      let resolve: (value: unknown) => void = () => {}
      vi.mocked(completeTwoFactorLogin).mockReturnValueOnce(
        new Promise((r) => {
          resolve = r
        }) as never,
      )
      submitWithCode('123456')
      await waitFor(() => expect(completeTwoFactorLogin).toHaveBeenCalled())
      unmount()
      await act(async () => {
        resolve(response(410, { code: 'GONE', message: 'x' }))
      })
      expect(onExpired).not.toHaveBeenCalled()
    })

    it('送信中は切り替えボタンが disabled になる', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockReturnValueOnce(
        new Promise(() => {}),
      )
      submitWithCode('123456')
      await waitFor(() => {
        expect(
          screen.getByRole('button', { name: 'リカバリーコードを使う' }),
        ).toBeDisabled()
      })
    })

    it('通信エラーは言語切り替えでも切り替え後の言語で表示し続ける', async () => {
      renderPage()
      vi.mocked(completeTwoFactorLogin).mockRejectedValueOnce(
        new TypeError('network'),
      )
      submitWithCode('123456')
      await screen.findByText('通信に失敗しました。もう一度お試しください。')
      await act(async () => {
        await i18n.changeLanguage('en')
      })
      expect(
        await screen.findByText('Communication failed. Please try again.'),
      ).toBeInTheDocument()
      await act(async () => {
        await i18n.changeLanguage('ja')
      })
    })
  })
})
