import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { changePassword } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import PasswordChangeDialog from './PasswordChangeDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, changePassword: vi.fn() }
})

const { mockToastSuccess } = vi.hoisted(() => ({ mockToastSuccess: vi.fn() }))
vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      success: mockToastSuccess,
      error: vi.fn(),
    }),
  }
})

const VALID_NEW_PASSWORD = 'NewPass1!'
const HINT =
  '8〜72文字で、英大文字・英小文字・数字・記号をそれぞれ1文字以上含めてください'
const REQUIRED = 'パスワードを入力してください'
const MISMATCH = 'パスワードが正しくありません'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const TOO_SHORT = 'パスワードは8文字以上で入力してください'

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
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const view = render(<PasswordChangeDialog open={open} {...props} />)
  return { ...props, ...view }
}

function currentInput() {
  return screen.getByLabelText('現在のパスワード')
}

function newInput() {
  return screen.getByLabelText('新しいパスワード')
}

function fill(current: string, next: string) {
  fireEvent.change(currentInput(), { target: { value: current } })
  fireEvent.change(newInput(), { target: { value: next } })
}

function submit() {
  fireEvent.click(screen.getByRole('button', { name: '変更する' }))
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

describe('PasswordChangeDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・入力欄・条件・「変更する」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: 'パスワードを変更' }),
    ).toBeInTheDocument()
    expect(currentInput()).toHaveAttribute('type', 'password')
    expect(newInput()).toHaveAttribute('type', 'password')
    expect(screen.getByText(HINT)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '変更する' })).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('閉じて開き直すと入力値を消す', () => {
    const { rerender, onClose, onAccountStale, onUnauthorized } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    const props = { onClose, onAccountStale, onUnauthorized }
    rerender(<PasswordChangeDialog open={false} {...props} />)
    rerender(<PasswordChangeDialog open {...props} />)
    expect(currentInput()).toHaveValue('')
    expect(newInput()).toHaveValue('')
  })

  it('両方とも空のまま送信すると、送信せずにそれぞれ入力を求める', async () => {
    renderDialog()
    submit()
    await waitFor(() => expect(screen.getAllByText(REQUIRED)).toHaveLength(2))
    expect(changePassword).not.toHaveBeenCalled()
  })

  it('新しいパスワードが条件を満たさなければ、送信せずに条件のエラーを表示する', async () => {
    renderDialog()
    fill('current-pass', 'Short1!')
    submit()
    expect(await screen.findByText(TOO_SHORT)).toBeInTheDocument()
    expect(changePassword).not.toHaveBeenCalled()
  })

  it('成功したら閉じて、トーストを表示し、アカウント情報を取得し直す', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(response(204))
    const { onClose, onAccountStale } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(changePassword).toHaveBeenCalledWith({
      currentPassword: 'current-pass',
      newPassword: VALID_NEW_PASSWORD,
    })
    expect(mockToastSuccess).toHaveBeenCalledWith('パスワードを変更しました')
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('PASSWORD_MISMATCHなら現在のパスワードだけ消し、その欄の下にエラーを表示する', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: 'Validation failed',
        details: [
          { field: 'currentPassword', code: 'PASSWORD_MISMATCH', message: '' },
        ],
      }),
    )
    const { onClose, onAccountStale } = renderDialog()
    fill('wrong-pass', VALID_NEW_PASSWORD)
    submit()
    expect(await screen.findByRole('alert')).toHaveTextContent(MISMATCH)
    expect(currentInput()).toHaveValue('')
    expect(currentInput()).toHaveAttribute('aria-invalid', 'true')
    expect(currentInput()).toHaveAccessibleDescription(MISMATCH)
    expect(newInput()).toHaveValue(VALID_NEW_PASSWORD)
    expect(onClose).not.toHaveBeenCalled()
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('現在のパスワードを入力し直すと「パスワードが正しくありません」を消す', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { field: 'currentPassword', code: 'PASSWORD_MISMATCH', message: '' },
        ],
      }),
    )
    renderDialog()
    fill('wrong-pass', VALID_NEW_PASSWORD)
    submit()
    await screen.findByText(MISMATCH)
    fireEvent.change(currentInput(), { target: { value: 'x' } })
    expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
  })

  describe('PASSWORD_MISMATCHの表示の後', () => {
    function mockMismatch() {
      vi.mocked(changePassword).mockResolvedValueOnce(
        response(400, {
          code: 'VALIDATION_ERROR',
          message: '',
          details: [
            {
              field: 'currentPassword',
              code: 'PASSWORD_MISMATCH',
              message: '',
            },
          ],
        }),
      )
    }

    it('空になった現在のパスワードの欄からフォーカスを外しても「パスワードが正しくありません」を表示し続ける', async () => {
      mockMismatch()
      renderDialog()
      // 入力して次の欄へ移ったときのblurで、欄はtouchedになっている
      fill('wrong-pass', VALID_NEW_PASSWORD)
      fireEvent.blur(currentInput())
      submit()
      await screen.findByText(MISMATCH)
      // blurの検証は非同期のため、終わるまで待ってから確かめる
      await act(async () => {
        fireEvent.blur(currentInput())
        await new Promise((r) => setTimeout(r, 0))
      })
      expect(screen.queryByText(REQUIRED)).not.toBeInTheDocument()
      expect(screen.getByText(MISMATCH)).toBeInTheDocument()
    })

    it('空のまま送信し直すと「パスワードを入力してください」に切り替える', async () => {
      mockMismatch()
      renderDialog()
      // 入力して次の欄へ移ったときのblurで、欄はtouchedになっている
      fill('wrong-pass', VALID_NEW_PASSWORD)
      fireEvent.blur(currentInput())
      submit()
      await screen.findByText(MISMATCH)
      fireEvent.blur(currentInput())
      submit()
      expect(await screen.findByText(REQUIRED)).toBeInTheDocument()
      expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
      expect(changePassword).toHaveBeenCalledTimes(1)
    })
  })

  it('サーバーが新しいパスワードの条件エラーを返したら、新しいパスワードの欄の下に表示する', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'newPassword', code: 'TOO_SHORT', message: '' }],
      }),
    )
    renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    expect(await screen.findByText(TOO_SHORT)).toBeInTheDocument()
    expect(newInput()).toHaveAttribute('aria-invalid', 'true')
    expect(currentInput()).toHaveValue('current-pass')
  })

  it('PASSWORD_NOT_SETなら閉じて、アカウント情報を取得し直す', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ code: 'PASSWORD_NOT_SET', message: '' }],
      }),
    )
    const { onClose, onAccountStale } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(onAccountStale).toHaveBeenCalled()
    expect(mockToastSuccess).not.toHaveBeenCalled()
  })

  it('401ならログイン状態を消してonUnauthorizedを呼ぶ', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
  })

  it.each([
    {
      name: '500',
      mock: () =>
        vi
          .mocked(changePassword)
          .mockResolvedValueOnce(
            response(500, { code: 'INTERNAL_ERROR', message: '' }),
          ),
    },
    {
      name: '通信の失敗',
      mock: () =>
        vi.mocked(changePassword).mockRejectedValueOnce(new Error('network')),
    },
  ])('$nameなら通信エラーを表示し、入力値を保持する', async ({ mock }) => {
    mock()
    const { onClose } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    expect(await screen.findByText(NETWORK)).toBeInTheDocument()
    expect(currentInput()).toHaveValue('current-pass')
    expect(newInput()).toHaveValue(VALID_NEW_PASSWORD)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('通信エラーの後、入力のエラーで送信が止まったら通信エラーを消す', async () => {
    vi.mocked(changePassword).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    await screen.findByText(NETWORK)
    fireEvent.change(newInput(), { target: { value: '' } })
    submit()
    expect(await screen.findByText(REQUIRED)).toBeInTheDocument()
    expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
    expect(changePassword).toHaveBeenCalledTimes(1)
  })

  it('送信中はEscapeでも閉じない', async () => {
    const pending = deferred<never>()
    vi.mocked(changePassword).mockReturnValueOnce(pending.promise)
    const { onClose } = renderDialog()
    fill('current-pass', VALID_NEW_PASSWORD)
    submit()
    await waitFor(() => expect(changePassword).toHaveBeenCalled())
    fireEvent.keyDown(currentInput(), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })
})
