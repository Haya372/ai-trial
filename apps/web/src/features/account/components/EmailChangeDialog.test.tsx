import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { requestEmailChange } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import EmailChangeDialog from './EmailChangeDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, requestEmailChange: vi.fn() }
})

const NEW_EMAIL = 'new@example.com'
const NETWORK_ERROR = '通信に失敗しました。もう一度お試しください。'
const REQUIRED_ERROR = 'メールアドレスを入力してください'
const INVALID_FORMAT_ERROR = '正しいメールアドレスを入力してください'
const SAME_AS_CURRENT_ERROR = '現在のメールアドレスと同じです。'
const TOO_MANY_REQUESTS_ERROR =
  '申請の回数が上限に達しました。しばらくしてからもう一度お試しください。'

function response(status: number, data: unknown = null) {
  return { status, data, headers: new Headers() } as never
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => {
    resolve = r
  })
  return { promise, resolve }
}

function renderDialog(open = true) {
  const props = {
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const view = render(<EmailChangeDialog open={open} {...props} />)
  return { ...props, ...view }
}

function emailInput() {
  return screen.getByLabelText('新しいメールアドレス')
}

function fill(value: string) {
  fireEvent.change(emailInput(), { target: { value } })
}

function submit() {
  fireEvent.click(screen.getByRole('button', { name: '確認メールを送信' }))
}

beforeEach(() => {
  useAuthStore.getState().setUser({
    id: '00000000-0000-4000-8000-000000000001',
    email: 'alice@example.com',
    displayName: 'Alice',
  })
})

afterEach(() => {
  vi.clearAllMocks()
})

describe('EmailChangeDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・入力欄・「確認メールを送信」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: 'メールアドレスを変更' }),
    ).toBeInTheDocument()
    expect(emailInput()).toHaveAttribute('type', 'email')
    expect(emailInput()).toHaveAttribute('autocomplete', 'email')
    expect(
      screen.getByRole('button', { name: '確認メールを送信' }),
    ).toBeInTheDocument()
  })

  it('空のまま送信すると、送信せずにメールアドレス入力を求める', async () => {
    renderDialog()
    submit()
    expect(await screen.findByText(REQUIRED_ERROR)).toBeInTheDocument()
    expect(requestEmailChange).not.toHaveBeenCalled()
  })

  it('形式不正なら、送信せずにエラーを表示する', async () => {
    renderDialog()
    // 'a@b' passes HTML5 type="email" validation but fails zod's email check
    fill('a@b')
    submit()
    expect(await screen.findByText(INVALID_FORMAT_ERROR)).toBeInTheDocument()
    expect(requestEmailChange).not.toHaveBeenCalled()
  })

  it('202なら送信済み本文と「閉じる」を表示し、onAccountStaleを呼ぶ', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(response(202))
    const { onAccountStale, onClose } = renderDialog()
    fill('  new@example.com  ')
    submit()
    await waitFor(() => {
      expect(
        screen.getByText(
          'new@example.com に確認メールを送信しました。メールのリンクを開くと、メールアドレスの変更が完了します。リンクの有効期限は24時間です。',
        ),
      ).toBeInTheDocument()
    })
    expect(onAccountStale).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: '閉じる' })).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: '確認メールを送信' }),
    ).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('400 SAME_AS_CURRENTなら入力欄の下にエラーを表示し、入力値を保持する', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'newEmail', code: 'SAME_AS_CURRENT', message: '' }],
      }),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(SAME_AS_CURRENT_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('400 INVALID_FORMATなら入力欄の下にエラーを表示し、入力値を保持する', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'newEmail', code: 'INVALID_FORMAT', message: '' }],
      }),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(INVALID_FORMAT_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('400（detailsなし）なら入力欄の下にエラーを表示し、入力値を保持する', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [],
      }),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(INVALID_FORMAT_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('429なら入力欄の下にエラーを表示し、入力値を保持する', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(429, { code: 'TOO_MANY_REQUESTS', message: '' }),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(TOO_MANY_REQUESTS_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('500なら入力欄の下に通信エラーを表示し、入力値を保持する', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(NETWORK_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('例外（通信失敗）なら入力欄の下に通信エラーを表示し、onAccountStaleを呼ばない', async () => {
    vi.mocked(requestEmailChange).mockRejectedValueOnce(
      new TypeError('Failed to fetch'),
    )
    const { onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    expect(await screen.findByText(NETWORK_ERROR)).toBeInTheDocument()
    expect(emailInput()).toHaveValue(NEW_EMAIL)
    expect(onAccountStale).not.toHaveBeenCalled()
  })

  it('401ならclearUserしてonUnauthorizedを呼ぶ。onAccountStaleは呼ばない', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized, onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
    expect(onAccountStale).not.toHaveBeenCalled()
  })

  it('403 REAUTH_REQUIREDならonReauthRequiredを呼ぶ。onAccountStaleは呼ばない', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { onReauthRequired, onAccountStale } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
    expect(onAccountStale).not.toHaveBeenCalled()
  })

  it('送信中は「キャンセル」が無効になる', async () => {
    const pending = deferred<never>()
    vi.mocked(requestEmailChange).mockReturnValueOnce(pending.promise)
    renderDialog()
    fill(NEW_EMAIL)
    submit()
    await waitFor(() => expect(requestEmailChange).toHaveBeenCalled())
    expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled()
  })

  it('送信中はEscapeで閉じない', async () => {
    const pending = deferred<never>()
    vi.mocked(requestEmailChange).mockReturnValueOnce(pending.promise)
    const { onClose } = renderDialog()
    fill(NEW_EMAIL)
    submit()
    await waitFor(() => expect(requestEmailChange).toHaveBeenCalled())
    fireEvent.keyDown(emailInput(), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })
})
