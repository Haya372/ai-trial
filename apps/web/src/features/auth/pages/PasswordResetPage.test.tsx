import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetPassword } from '../../../api/generated'
import PasswordResetPage from './PasswordResetPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, resetPassword: vi.fn() }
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

const { mockToastError, mockToastSuccess } = vi.hoisted(() => ({
  mockToastError: vi.fn(),
  mockToastSuccess: vi.fn(),
}))

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      error: mockToastError,
      success: mockToastSuccess,
    }),
  }
})

const TOKEN = 'reset-token-123'
const VALID_PASSWORD = 'SecurePass1!'
const MISSING_TOKEN_MESSAGE =
  '再設定リンクを確認できませんでした。メールのリンクをもう一度開いてください'
const LINK_INVALID_MESSAGE =
  'この再設定リンクは無効か、有効期限が切れています。もう一度パスワードの再設定を申請してください'

function openWithHash(hash: string) {
  window.history.replaceState(null, '', `/password-reset${hash}`)
}

function submitPassword(password: string) {
  fireEvent.change(screen.getByLabelText(/新しいパスワード/), {
    target: { value: password },
  })
  fireEvent.click(screen.getByRole('button', { name: /再設定する/ }))
}

function mockResponse(status: number, data?: unknown) {
  vi.mocked(resetPassword).mockResolvedValueOnce({
    data,
    status,
    headers: new Headers(),
  } as never)
}

function storedValues(storage: Storage): string[] {
  return Object.keys(storage).map((key) => storage.getItem(key) ?? '')
}

describe('PasswordResetPage', () => {
  beforeEach(() => {
    vi.mocked(resetPassword).mockReset()
    mockToastError.mockReset()
    mockToastSuccess.mockReset()
    openWithHash(`#token=${TOKEN}`)
  })

  afterEach(() => {
    window.history.replaceState(null, '', '/')
  })

  describe('token in the URL fragment', () => {
    it('removes the token from the URL after reading it, keeping the path', async () => {
      expect(window.location.hash).toBe(`#token=${TOKEN}`)
      render(<PasswordResetPage />)
      await waitFor(() => {
        expect(window.location.hash).toBe('')
      })
      expect(window.location.pathname).toBe('/password-reset')
      expect(window.location.href).not.toContain(TOKEN)
    })

    it('sends the token read from the fragment with the entered password', async () => {
      mockResponse(204)
      render(<PasswordResetPage />)
      submitPassword(VALID_PASSWORD)
      await waitFor(() => {
        expect(resetPassword).toHaveBeenCalledWith({
          token: TOKEN,
          password: VALID_PASSWORD,
        })
      })
    })

    it('does not keep the token in localStorage or sessionStorage', async () => {
      mockResponse(204)
      render(<PasswordResetPage />)
      submitPassword(VALID_PASSWORD)
      await waitFor(() => {
        expect(resetPassword).toHaveBeenCalled()
      })
      for (const value of [
        ...storedValues(window.localStorage),
        ...storedValues(window.sessionStorage),
      ]) {
        expect(value).not.toContain(TOKEN)
      }
    })
  })

  describe('without a token', () => {
    it.each([
      { name: 'no fragment', hash: '' },
      { name: 'an empty token', hash: '#token=' },
    ])(
      'asks to open the email link again and hides the form when there is $name',
      ({ hash }) => {
        openWithHash(hash)
        render(<PasswordResetPage />)
        expect(screen.getByText(MISSING_TOKEN_MESSAGE)).toBeInTheDocument()
        expect(
          screen.getByRole('link', { name: /パスワードの再設定を申請する/ }),
        ).toHaveAttribute('href', '/password-reset/request')
        expect(
          screen.queryByLabelText(/新しいパスワード/),
        ).not.toBeInTheDocument()
        expect(
          screen.queryByRole('button', { name: /再設定する/ }),
        ).not.toBeInTheDocument()
      },
    )

    it('asks to open the email link again after a reload removed the token', async () => {
      const { unmount } = render(<PasswordResetPage />)
      await waitFor(() => {
        expect(window.location.hash).toBe('')
      })
      unmount()
      render(<PasswordResetPage />)
      expect(screen.getByText(MISSING_TOKEN_MESSAGE)).toBeInTheDocument()
    })
  })

  describe('client-side validation', () => {
    it.each([
      { name: 'empty', password: '', message: 'パスワードを入力してください' },
      {
        name: 'containing a non-ASCII character',
        password: 'Pässword1!',
        message:
          'パスワードには半角の英数字・記号・スペースだけを使ってください',
      },
      {
        name: '7 characters',
        password: 'Aa1!aaa',
        message: 'パスワードは8文字以上で入力してください',
      },
      {
        name: '73 characters',
        password: `Aa1!${'a'.repeat(69)}`,
        message: 'パスワードは72文字以内で入力してください',
      },
      {
        name: 'missing an uppercase letter',
        password: 'password1!',
        message:
          '英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください',
      },
      {
        name: 'missing a symbol',
        password: 'Password12',
        message:
          '英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください',
      },
    ])(
      'shows "$message" and does not call the API when the password is $name',
      async ({ password, message }) => {
        render(<PasswordResetPage />)
        submitPassword(password)
        expect(await screen.findByText(message)).toBeInTheDocument()
        expect(resetPassword).not.toHaveBeenCalled()
      },
    )

    it.each([
      { name: '8 characters', password: 'Aa1!aaaa' },
      { name: '72 characters', password: `Aa1!${'a'.repeat(68)}` },
      { name: 'containing a space', password: 'Secure Pass1' },
    ])('calls the API when the password is $name', async ({ password }) => {
      mockResponse(204)
      render(<PasswordResetPage />)
      submitPassword(password)
      await waitFor(() => {
        expect(resetPassword).toHaveBeenCalledWith({ token: TOKEN, password })
      })
    })
  })

  describe('API responses', () => {
    it('shows a success toast and calls onSuccess on 204', async () => {
      mockResponse(204)
      const onSuccess = vi.fn()
      render(<PasswordResetPage onSuccess={onSuccess} />)
      submitPassword(VALID_PASSWORD)
      await waitFor(() => {
        expect(onSuccess).toHaveBeenCalledTimes(1)
      })
      expect(mockToastSuccess).toHaveBeenCalledWith(
        'パスワードを再設定しました',
      )
    })

    it('disables the submit button while sending', async () => {
      vi.mocked(resetPassword).mockReturnValueOnce(new Promise(() => {}))
      render(<PasswordResetPage />)
      submitPassword(VALID_PASSWORD)
      await waitFor(() => {
        const button = screen.getByRole('button', { name: /再設定する/ })
        expect(button).toBeDisabled()
        expect(button).toHaveAttribute('aria-busy', 'true')
      })
    })

    it.each([
      {
        code: 'TOO_SHORT',
        message: 'パスワードは8文字以上で入力してください',
      },
      {
        code: 'TOO_LONG',
        message: 'パスワードは72文字以内で入力してください',
      },
      {
        code: 'INVALID_CHARACTER',
        message:
          'パスワードには半角の英数字・記号・スペースだけを使ってください',
      },
      {
        code: 'INSUFFICIENT_COMPLEXITY',
        message:
          '英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください',
      },
    ])(
      'shows the unmet condition on the password field when the API returns 400 $code',
      async ({ code, message }) => {
        mockResponse(400, {
          code: 'VALIDATION_ERROR',
          message: 'Validation failed',
          details: [{ field: 'password', code, message: 'error' }],
        })
        render(<PasswordResetPage />)
        submitPassword(VALID_PASSWORD)
        expect(await screen.findByText(message)).toBeInTheDocument()
        expect(screen.getByLabelText(/新しいパスワード/)).toHaveValue(
          VALID_PASSWORD,
        )
        expect(mockToastError).not.toHaveBeenCalled()
      },
    )

    it.each([
      {
        name: '400 without a password detail',
        status: 400,
        data: {
          code: 'VALIDATION_ERROR',
          message: 'Validation failed',
          details: [],
        },
        message: '入力内容を確認してください',
      },
      {
        name: '500',
        status: 500,
        data: { code: 'INTERNAL_ERROR', message: 'error' },
        message:
          'サーバーエラーが発生しました。しばらく経ってから再試行してください',
      },
    ])(
      'shows an error toast and keeps the form when the API returns $name',
      async ({ status, data, message }) => {
        mockResponse(status, data)
        render(<PasswordResetPage />)
        submitPassword(VALID_PASSWORD)
        await waitFor(() => {
          expect(mockToastError).toHaveBeenCalledWith(message)
        })
        expect(screen.getByLabelText(/新しいパスワード/)).toHaveValue(
          VALID_PASSWORD,
        )
      },
    )

    it('shows the fallback error toast and keeps the form when the request throws', async () => {
      vi.mocked(resetPassword).mockRejectedValueOnce(
        new TypeError('Failed to fetch'),
      )
      render(<PasswordResetPage />)
      submitPassword(VALID_PASSWORD)
      await waitFor(() => {
        expect(mockToastError).toHaveBeenCalledWith(
          'パスワードの再設定に失敗しました',
        )
      })
      expect(screen.getByLabelText(/新しいパスワード/)).toHaveValue(
        VALID_PASSWORD,
      )
    })

    it('shows that the link is invalid with a link to request again on 410', async () => {
      mockResponse(410, { code: 'GONE', message: 'gone' })
      const onSuccess = vi.fn()
      render(<PasswordResetPage onSuccess={onSuccess} />)
      expect(screen.getByLabelText(/新しいパスワード/)).toBeInTheDocument()
      submitPassword(VALID_PASSWORD)
      expect(await screen.findByText(LINK_INVALID_MESSAGE)).toBeInTheDocument()
      expect(
        screen.getByRole('link', { name: /パスワードの再設定を申請する/ }),
      ).toHaveAttribute('href', '/password-reset/request')
      expect(
        screen.queryByLabelText(/新しいパスワード/),
      ).not.toBeInTheDocument()
      expect(onSuccess).not.toHaveBeenCalled()
      expect(mockToastError).not.toHaveBeenCalled()
    })
  })

  it('renders a link back to the login page', () => {
    render(<PasswordResetPage />)
    expect(
      screen.getByRole('link', { name: /ログイン画面に戻る/ }),
    ).toHaveAttribute('href', '/login')
  })

  it('describes the password field with the password conditions', () => {
    render(<PasswordResetPage />)
    expect(
      screen.getByLabelText(/新しいパスワード/),
    ).toHaveAccessibleDescription(
      '8〜72文字で、英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください',
    )
  })
})
