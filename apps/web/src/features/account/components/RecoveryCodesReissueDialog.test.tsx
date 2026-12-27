import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reissueRecoveryCodes } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import RecoveryCodesReissueDialog from './RecoveryCodesReissueDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, reissueRecoveryCodes: vi.fn() }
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

const TITLE = 'リカバリーコードを再発行'
const DESCRIPTION =
  '再発行すると、今までのリカバリーコードはすべて使えなくなります。'
const PASSWORD_LABEL = 'パスワード'
const CODE_LABEL = '認証アプリのコード'
const SUBMIT = '再発行する'
const MISMATCH = 'パスワードまたはコードが正しくありません'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const NOT_ENABLED = '2要素認証はすでに無効です。'
const INVALID_FORMAT = '6桁の数字を入力してください'
const RECOVERY_CODES = Array.from({ length: 10 }, (_, i) => `abcd${i}-efgh${i}`)

function response(status: number, data: unknown = null) {
  return { status, data, headers: new Headers() } as never
}

function renderDialog(open = true) {
  const props = {
    onClose: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const result = render(<RecoveryCodesReissueDialog open={open} {...props} />)
  return { ...props, ...result }
}

function passwordInput() {
  return screen.getByLabelText(PASSWORD_LABEL) as HTMLInputElement
}

function codeInput() {
  return screen.getByLabelText(CODE_LABEL) as HTMLInputElement
}

function submit(password: string, code: string) {
  fireEvent.change(passwordInput(), { target: { value: password } })
  fireEvent.change(codeInput(), { target: { value: code } })
  fireEvent.click(screen.getByRole('button', { name: SUBMIT }))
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
  useAuthStore.setState({ user: null })
})

describe('RecoveryCodesReissueDialog（入力）', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・本文・パスワードと認証アプリのコードの入力欄を表示する', () => {
    renderDialog()

    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()
    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument()
    expect(passwordInput()).toHaveAttribute('type', 'password')
    expect(codeInput()).toBeInTheDocument()
  })

  it('「キャンセル」で onClose を呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('入力中はEscapeで onClose を呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.keyDown(passwordInput(), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('パスワードが空なら送信せず、「パスワードを入力してください」を表示する', async () => {
    renderDialog()
    submit('', '123456')

    expect(
      await screen.findByText('パスワードを入力してください'),
    ).toBeInTheDocument()
    expect(reissueRecoveryCodes).not.toHaveBeenCalled()
  })

  it.each(['', '   '])(
    'コードが「%s」なら送信せず、「コードを入力してください」を表示する',
    async (code) => {
      renderDialog()
      submit('Passw0rd!', code)

      expect(
        await screen.findByText('コードを入力してください'),
      ).toBeInTheDocument()
      expect(screen.queryByText(INVALID_FORMAT)).not.toBeInTheDocument()
      expect(reissueRecoveryCodes).not.toHaveBeenCalled()
    },
  )

  it.each(['12345', '1234567', '12a456', '１２３４５６', 'abcde-fghjk'])(
    'コードが「%s」なら6桁の数字でないため送信せず、「6桁の数字を入力してください」を表示する',
    async (code) => {
      renderDialog()
      submit('Passw0rd!', code)

      expect(await screen.findByText(INVALID_FORMAT)).toBeInTheDocument()
      expect(reissueRecoveryCodes).not.toHaveBeenCalled()
    },
  )

  it('前後の空白を除いたコードと、そのままのパスワードを送信する', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    renderDialog()
    submit(' Passw0rd! ', ' 123456 ')

    await waitFor(() =>
      expect(reissueRecoveryCodes).toHaveBeenCalledWith({
        password: ' Passw0rd! ',
        code: '123456',
      }),
    )
  })
})

describe('RecoveryCodesReissueDialog（応答）', () => {
  it('再発行したら「リカバリーコードを控えてください」に切り替え、新しいコードを表示してアカウント情報を取得し直す', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const { onAccountStale, onClose } = renderDialog()
    submit('Passw0rd!', '123456')

    expect(
      await screen.findByRole('heading', {
        name: 'リカバリーコードを控えてください',
      }),
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toEqual(
      RECOVERY_CODES,
    )
    expect(screen.queryByLabelText(PASSWORD_LABEL)).not.toBeInTheDocument()
    expect(onAccountStale).toHaveBeenCalledTimes(1)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('一致しなければ「パスワードまたはコードが正しくありません」を表示し、パスワードとコードの入力値を消す', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { field: '', code: 'PASSWORD_OR_CODE_MISMATCH', message: '' },
        ],
      }),
    )
    const { onAccountStale } = renderDialog()
    submit('Passw0rd!', '123456')

    expect(await screen.findByRole('alert')).toHaveTextContent(MISMATCH)
    expect(passwordInput()).toHaveValue('')
    expect(codeInput()).toHaveValue('')
    expect(onAccountStale).toHaveBeenCalledTimes(1)
  })

  it('不一致のとき、パスワード欄とコード欄のどちらからも不一致の理由を読める', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { field: '', code: 'PASSWORD_OR_CODE_MISMATCH', message: '' },
        ],
      }),
    )
    renderDialog()
    submit('Passw0rd!', '123456')
    await screen.findByRole('alert')

    expect(passwordInput()).toHaveAccessibleDescription(MISMATCH)
    expect(codeInput()).toHaveAccessibleDescription(MISMATCH)
  })

  it('不一致の表示は、入力を変えると消え、次の送信まで「6桁の数字を入力してください」を表示しない', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { field: '', code: 'PASSWORD_OR_CODE_MISMATCH', message: '' },
        ],
      }),
    )
    renderDialog()
    submit('Passw0rd!', '123456')
    await screen.findByText(MISMATCH)

    fireEvent.change(codeInput(), { target: { value: '1' } })
    // Validation would finish asynchronously if the change triggered it, so
    // wait before checking that nothing is shown.
    await new Promise((r) => setTimeout(r, 0))

    expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
    expect(screen.queryByText(INVALID_FORMAT)).not.toBeInTheDocument()
  })

  it('409 TWO_FACTOR_NOT_ENABLEDなら、トーストを表示してアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'TWO_FACTOR_NOT_ENABLED', message: '' }],
      }),
    )
    const { onClose, onAccountStale } = renderDialog()
    submit('Passw0rd!', '123456')

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(mockToastError).toHaveBeenCalledWith(NOT_ENABLED)
    expect(onAccountStale).toHaveBeenCalledTimes(1)
  })

  it('401なら、ストアのユーザーを破棄して onUnauthorized を呼び、アカウント情報は取得し直さない', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(response(401))
    const { onUnauthorized, onAccountStale } = renderDialog()
    submit('Passw0rd!', '123456')

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalledTimes(1))
    expect(useAuthStore.getState().user).toBeNull()
    expect(onAccountStale).not.toHaveBeenCalled()
  })

  it.each([
    ['500', () => Promise.resolve(response(500))],
    ['通信の失敗', () => Promise.reject(new TypeError('Failed to fetch'))],
    [
      'details のない400',
      () =>
        Promise.resolve(
          response(400, { code: 'VALIDATION_ERROR', message: '', details: [] }),
        ),
    ],
  ])(
    '%sなら「通信に失敗しました。」を表示し、入力値を残す',
    async (_, failure) => {
      vi.mocked(reissueRecoveryCodes).mockImplementationOnce(failure as never)
      const { onClose } = renderDialog()
      submit('Passw0rd!', '123456')

      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
      expect(passwordInput()).toHaveValue('Passw0rd!')
      expect(codeInput()).toHaveValue('123456')
      expect(onClose).not.toHaveBeenCalled()
    },
  )

  it('通信失敗の後、入力の検証で止まった送信では通信失敗の表示を消す', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(response(500))
    renderDialog()
    submit('Passw0rd!', '123456')
    await screen.findByText(NETWORK)

    submit('Passw0rd!', '12')

    await screen.findByText(INVALID_FORMAT)
    expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
  })

  it('送信中はEscapeでも閉じない', async () => {
    vi.mocked(reissueRecoveryCodes).mockReturnValueOnce(new Promise(() => {}))
    const { onClose } = renderDialog()
    submit('Passw0rd!', '123456')
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled(),
    )

    fireEvent.keyDown(passwordInput(), { key: 'Escape' })

    expect(onClose).not.toHaveBeenCalled()
  })
})

describe('RecoveryCodesReissueDialog（リカバリーコードの表示）', () => {
  async function renderRecoveryCodes() {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const props = renderDialog()
    submit('Passw0rd!', '123456')
    await screen.findByRole('heading', {
      name: 'リカバリーコードを控えてください',
    })
    return props
  }

  it('Escapeでは閉じない', async () => {
    const { onClose } = await renderRecoveryCodes()
    fireEvent.keyDown(screen.getByRole('button', { name: '閉じる' }), {
      key: 'Escape',
    })
    expect(onClose).not.toHaveBeenCalled()
  })

  it('ダイアログの外側のクリックでは閉じない', async () => {
    const { onClose } = await renderRecoveryCodes()
    fireEvent.pointerDown(document.body)
    fireEvent.mouseDown(document.body)
    fireEvent.pointerUp(document.body)
    fireEvent.mouseUp(document.body)
    fireEvent.click(document.body)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('「閉じる」で onClose を呼ぶ', async () => {
    const { onClose } = await renderRecoveryCodes()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('閉じてから開き直すと、リカバリーコードではなく入力欄を表示する', async () => {
    const { rerender, onClose, onAccountStale, onUnauthorized } =
      await renderRecoveryCodes()
    const props = { onClose, onAccountStale, onUnauthorized }
    rerender(<RecoveryCodesReissueDialog open={false} {...props} />)
    rerender(<RecoveryCodesReissueDialog open {...props} />)

    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()
    expect(passwordInput()).toHaveValue('')
    expect(screen.queryByText(RECOVERY_CODES[0])).not.toBeInTheDocument()
  })
})

describe('RecoveryCodesReissueDialog（閉じるアニメーション中）', () => {
  beforeEach(() => {
    // Same stub as TwoFactorDisableDialog.test.tsx: keep the popup mounted as
    // a browser does while the dialog fades out.
    Object.defineProperty(Element.prototype, 'getAnimations', {
      configurable: true,
      value: () => [
        {
          effect: { getTiming: () => ({ duration: 200, iterations: 1 }) },
          finished: new Promise(() => {}),
        },
      ],
    })
  })

  afterEach(() => {
    delete (Element.prototype as { getAnimations?: unknown }).getAnimations
  })

  it('入力中に閉じると、閉じるアニメーションの間は見出しと入力欄を表示したまま消える', () => {
    const { rerender, onClose, onAccountStale, onUnauthorized } = renderDialog()
    const props = { onClose, onAccountStale, onUnauthorized }
    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()

    rerender(<RecoveryCodesReissueDialog open={false} {...props} />)

    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()
    expect(passwordInput()).toBeInTheDocument()
  })

  it('リカバリーコードの表示を閉じると、閉じるアニメーションの間は見出しとコードを表示したまま消える', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const { rerender, onClose, onAccountStale, onUnauthorized } = renderDialog()
    const props = { onClose, onAccountStale, onUnauthorized }
    submit('Passw0rd!', '123456')
    await screen.findByText(RECOVERY_CODES[0])

    rerender(<RecoveryCodesReissueDialog open={false} {...props} />)

    expect(
      screen.getByRole('heading', { name: 'リカバリーコードを控えてください' }),
    ).toBeInTheDocument()
    expect(screen.getByText(RECOVERY_CODES[0])).toBeInTheDocument()
  })

  it('リカバリーコードを閉じた直後に開き直すと、コードではなく入力欄を表示する', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const { rerender, onClose, onAccountStale, onUnauthorized } = renderDialog()
    const props = { onClose, onAccountStale, onUnauthorized }
    submit('Passw0rd!', '123456')
    await screen.findByText(RECOVERY_CODES[0])

    rerender(<RecoveryCodesReissueDialog open={false} {...props} />)
    rerender(<RecoveryCodesReissueDialog open {...props} />)

    expect(screen.queryByText(RECOVERY_CODES[0])).not.toBeInTheDocument()
    expect(passwordInput()).toHaveValue('')
  })

  it('リカバリーコードを閉じた直後に開き直すと、入力中なのでEscapeで閉じられる', async () => {
    vi.mocked(reissueRecoveryCodes).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const { rerender, onClose, onAccountStale, onUnauthorized } = renderDialog()
    const props = { onClose, onAccountStale, onUnauthorized }
    submit('Passw0rd!', '123456')
    await screen.findByText(RECOVERY_CODES[0])

    rerender(<RecoveryCodesReissueDialog open={false} {...props} />)
    rerender(<RecoveryCodesReissueDialog open {...props} />)
    fireEvent.keyDown(passwordInput(), { key: 'Escape' })

    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
