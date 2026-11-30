import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { requestPasswordReset } from '../../../api/generated'
import PasswordResetRequestPage from './PasswordResetRequestPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, requestPasswordReset: vi.fn() }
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

const { mockToastError } = vi.hoisted(() => ({ mockToastError: vi.fn() }))

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), { error: mockToastError }),
  }
})

const COMPLETED_MESSAGE =
  '登録済みのメールアドレスであれば、パスワード再設定用のメールを送信しました'

function submitEmail(email: string) {
  fireEvent.change(screen.getByLabelText(/メールアドレス/), {
    target: { value: email },
  })
  fireEvent.click(screen.getByRole('button', { name: /送信/ }))
}

describe('PasswordResetRequestPage', () => {
  beforeEach(() => {
    vi.mocked(requestPasswordReset).mockReset()
    mockToastError.mockReset()
  })

  it('shows a validation error and does not call the API when email is empty', async () => {
    render(<PasswordResetRequestPage />)
    fireEvent.click(screen.getByRole('button', { name: /送信/ }))
    await waitFor(() => {
      expect(
        screen.getByText(/メールアドレスを入力してください/),
      ).toBeInTheDocument()
    })
    expect(requestPasswordReset).not.toHaveBeenCalled()
  })

  it('shows a validation error when the email field loses focus with an invalid format', async () => {
    render(<PasswordResetRequestPage />)
    const input = screen.getByLabelText(/メールアドレス/)
    fireEvent.change(input, { target: { value: 'not-an-email' } })
    fireEvent.blur(input)
    await waitFor(() => {
      expect(
        screen.getByText(/正しいメールアドレスを入力してください/),
      ).toBeInTheDocument()
    })
  })

  // "a@b" はブラウザの type="email" の検証を通るため、送信時の zod の検証で弾けることを確かめる
  it('shows a validation error and does not call the API when submitting an email without a TLD', async () => {
    render(<PasswordResetRequestPage />)
    submitEmail('a@b')
    await waitFor(() => {
      expect(
        screen.getByText(/正しいメールアドレスを入力してください/),
      ).toBeInTheDocument()
    })
    expect(requestPasswordReset).not.toHaveBeenCalled()
  })

  it('sends the entered email and shows the completion message on 202', async () => {
    vi.mocked(requestPasswordReset).mockResolvedValueOnce({
      data: undefined,
      status: 202,
      headers: new Headers(),
    } as never)
    render(<PasswordResetRequestPage />)
    submitEmail('test@example.com')
    expect(await screen.findByText(COMPLETED_MESSAGE)).toBeInTheDocument()
    expect(requestPasswordReset).toHaveBeenCalledWith({
      email: 'test@example.com',
    })
    expect(screen.queryByLabelText(/メールアドレス/)).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /送信/ }),
    ).not.toBeInTheDocument()
  })

  it('disables the submit button while sending', async () => {
    vi.mocked(requestPasswordReset).mockReturnValueOnce(new Promise(() => {}))
    render(<PasswordResetRequestPage />)
    submitEmail('test@example.com')
    await waitFor(() => {
      const button = screen.getByRole('button', { name: /送信/ })
      expect(button).toBeDisabled()
      expect(button).toHaveAttribute('aria-busy', 'true')
    })
  })

  it.each([
    {
      status: 400,
      code: 'VALIDATION_ERROR',
      message: '入力内容を確認してください',
    },
    {
      status: 500,
      code: 'INTERNAL_ERROR',
      message:
        'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    },
  ])(
    'shows an error toast and keeps the form when the API returns $status',
    async ({ status, code, message }) => {
      vi.mocked(requestPasswordReset).mockResolvedValueOnce({
        data: { code, message: 'error' },
        status,
        headers: new Headers(),
      } as never)
      render(<PasswordResetRequestPage />)
      submitEmail('test@example.com')
      await waitFor(() => {
        expect(mockToastError).toHaveBeenCalledWith(message)
      })
      expect(screen.getByLabelText(/メールアドレス/)).toHaveValue(
        'test@example.com',
      )
      expect(screen.queryByText(COMPLETED_MESSAGE)).not.toBeInTheDocument()
    },
  )

  it('shows the fallback error toast and keeps the form when the request throws', async () => {
    vi.mocked(requestPasswordReset).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    )
    render(<PasswordResetRequestPage />)
    submitEmail('test@example.com')
    await waitFor(() => {
      expect(mockToastError).toHaveBeenCalledWith('送信に失敗しました')
    })
    expect(screen.getByLabelText(/メールアドレス/)).toHaveValue(
      'test@example.com',
    )
    expect(screen.queryByText(COMPLETED_MESSAGE)).not.toBeInTheDocument()
  })

  it('renders a link back to the login page', () => {
    render(<PasswordResetRequestPage />)
    expect(
      screen.getByRole('link', { name: /ログイン画面に戻る/ }),
    ).toHaveAttribute('href', '/login')
  })

  it('keeps the link back to the login page after the request is completed', async () => {
    vi.mocked(requestPasswordReset).mockResolvedValueOnce({
      data: undefined,
      status: 202,
      headers: new Headers(),
    } as never)
    render(<PasswordResetRequestPage />)
    submitEmail('test@example.com')
    await screen.findByText(COMPLETED_MESSAGE)
    expect(
      screen.getByRole('link', { name: /ログイン画面に戻る/ }),
    ).toHaveAttribute('href', '/login')
  })
})
