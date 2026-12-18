import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setupPassword } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import PasswordSetupDialog from './PasswordSetupDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, setupPassword: vi.fn() }
})

const { mockToastSuccess, mockToastError } = vi.hoisted(() => ({
  mockToastSuccess: vi.fn(),
  mockToastError: vi.fn(),
}))
vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      success: mockToastSuccess,
      error: mockToastError,
    }),
  }
})

const VALID_NEW_PASSWORD = 'NewPass1!'
const HINT =
  '8〜72文字で、英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください'
const REQUIRED = 'パスワードを入力してください'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const COMPLEXITY =
  '英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください'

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
  const view = render(<PasswordSetupDialog open={open} {...props} />)
  return { ...props, ...view }
}

function newInput() {
  return screen.getByLabelText('新しいパスワード')
}

function fill(value: string) {
  fireEvent.change(newInput(), { target: { value } })
}

function submit() {
  fireEvent.click(screen.getByRole('button', { name: '設定する' }))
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

describe('PasswordSetupDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・入力欄・条件・「設定する」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: 'パスワードを設定' }),
    ).toBeInTheDocument()
    expect(newInput()).toHaveAttribute('type', 'password')
    expect(screen.getByText(HINT)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '設定する' })).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('空のまま送信すると、送信せずに入力を求める', async () => {
    renderDialog()
    submit()
    expect(await screen.findByText(REQUIRED)).toBeInTheDocument()
    expect(setupPassword).not.toHaveBeenCalled()
  })

  it('条件を満たさなければ、送信せずに条件のエラーを表示する', async () => {
    renderDialog()
    fill('newpass1!')
    submit()
    expect(await screen.findByText(COMPLEXITY)).toBeInTheDocument()
    expect(setupPassword).not.toHaveBeenCalled()
  })

  it('成功したら閉じて、トーストを表示し、アカウント情報を取得し直す', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(response(204))
    const { onClose, onAccountStale } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(setupPassword).toHaveBeenCalledWith({
      newPassword: VALID_NEW_PASSWORD,
    })
    expect(mockToastSuccess).toHaveBeenCalledWith('パスワードを設定しました')
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('サーバーが条件エラーを返したら、入力欄の下に表示する', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          {
            field: 'newPassword',
            code: 'INSUFFICIENT_COMPLEXITY',
            message: '',
          },
        ],
      }),
    )
    const { onClose } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    expect(await screen.findByText(COMPLEXITY)).toBeInTheDocument()
    expect(newInput()).toHaveAttribute('aria-invalid', 'true')
    expect(onClose).not.toHaveBeenCalled()
  })

  it('PASSWORD_ALREADY_SETなら閉じて、トーストを表示し、アカウント情報を取得し直す', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ code: 'PASSWORD_ALREADY_SET', message: '' }],
      }),
    )
    const { onClose, onAccountStale } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(mockToastError).toHaveBeenCalledWith(
      'パスワードはすでに設定されています。',
    )
    expect(onAccountStale).toHaveBeenCalled()
    expect(mockToastSuccess).not.toHaveBeenCalled()
  })

  it('REAUTH_REQUIREDならonReauthRequiredを呼ぶ', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { onReauthRequired, onClose } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
    expect(onClose).not.toHaveBeenCalled()
  })

  it('401ならログイン状態を消してonUnauthorizedを呼ぶ', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
  })

  it.each([
    {
      name: '500',
      mock: () =>
        vi
          .mocked(setupPassword)
          .mockResolvedValueOnce(
            response(500, { code: 'INTERNAL_ERROR', message: '' }),
          ),
    },
    {
      name: '通信の失敗',
      mock: () =>
        vi.mocked(setupPassword).mockRejectedValueOnce(new Error('network')),
    },
  ])('$nameなら通信エラーを表示し、入力値を保持する', async ({ mock }) => {
    mock()
    const { onClose } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    expect(await screen.findByText(NETWORK)).toBeInTheDocument()
    expect(newInput()).toHaveValue(VALID_NEW_PASSWORD)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('通信エラーの後、入力のエラーで送信が止まったら通信エラーを消す', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await screen.findByText(NETWORK)
    fill('')
    submit()
    expect(await screen.findByText(REQUIRED)).toBeInTheDocument()
    expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
    expect(setupPassword).toHaveBeenCalledTimes(1)
  })

  it('送信中はEscapeでも閉じない', async () => {
    const pending = deferred<never>()
    vi.mocked(setupPassword).mockReturnValueOnce(pending.promise)
    const { onClose } = renderDialog()
    fill(VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(setupPassword).toHaveBeenCalled())
    fireEvent.keyDown(newInput(), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })
})
