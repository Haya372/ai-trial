import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { type ReactNode, StrictMode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  enableTwoFactorAuthentication,
  startTwoFactorRegistration,
} from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import TwoFactorEnableDialog from './TwoFactorEnableDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    startTwoFactorRegistration: vi.fn(),
    enableTwoFactorAuthentication: vi.fn(),
  }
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

const TITLE = '2要素認証を有効にする'
const SECRET = 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP'
const OTPAUTH_URI = `otpauth://totp/AI%20Trial:alice@example.com?secret=${SECRET}&issuer=AI%20Trial&algorithm=SHA1&digits=6&period=30`
const RECOVERY_CODES = Array.from({ length: 10 }, (_, i) => `abcd${i}-efgh${i}`)
const ALREADY_ENABLED = '2要素認証はすでに有効です。'
const CODE_MISMATCH =
  'コードが正しくありません。認証アプリの時刻が正しいか確認して、もう一度入力してください。'
const EXPIRED = '登録の有効期限が切れました。もう一度お試しください。'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const INVALID_FORMAT = '6桁の数字を入力してください'

function response(status: number, data: unknown = null) {
  return { status, data, headers: new Headers() } as never
}

function conflict(detailCode: string) {
  return response(409, {
    code: 'CONFLICT',
    message: '',
    details: [{ field: '', code: detailCode, message: '' }],
  })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => {
    resolve = r
  })
  return { promise, resolve }
}

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={new QueryClient()}>
      {children}
    </QueryClientProvider>
  )
}

function renderDialog(open = true) {
  const props = {
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const result = render(<TwoFactorEnableDialog open={open} {...props} />, {
    wrapper,
  })
  return { ...props, ...result }
}

function mockStarted() {
  vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(
    response(200, { secret: SECRET, otpauthUri: OTPAUTH_URI }),
  )
}

async function renderReady() {
  mockStarted()
  const props = renderDialog()
  await screen.findByLabelText('認証コード')
  return props
}

function codeInput() {
  return screen.getByLabelText('認証コード') as HTMLInputElement
}

function submit(code: string) {
  fireEvent.change(codeInput(), { target: { value: code } })
  fireEvent.click(screen.getByRole('button', { name: '有効にする' }))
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

describe('TwoFactorEnableDialog（登録の開始）', () => {
  it('閉じているときは何も表示せず、登録を開始しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(startTwoFactorRegistration).not.toHaveBeenCalled()
  })

  it('開くと「準備しています…」を表示して登録を開始する', () => {
    vi.mocked(startTwoFactorRegistration).mockReturnValueOnce(
      new Promise(() => {}),
    )
    renderDialog()

    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()
    expect(screen.getByText('準備しています…')).toBeInTheDocument()
    expect(startTwoFactorRegistration).toHaveBeenCalledTimes(1)
  })

  it('StrictModeで描画しても、登録の開始は1回だけ要求する', async () => {
    mockStarted()
    render(
      <StrictMode>
        <TwoFactorEnableDialog
          open
          onClose={vi.fn()}
          onReauthRequired={vi.fn()}
          onAccountStale={vi.fn()}
          onUnauthorized={vi.fn()}
        />
      </StrictMode>,
      { wrapper },
    )

    expect(await screen.findByLabelText('認証コード')).toBeInTheDocument()
    expect(startTwoFactorRegistration).toHaveBeenCalledTimes(1)
  })

  it('開始に成功したら、QRコード・4文字区切りの秘密鍵・「認証コード」入力欄を表示する', async () => {
    await renderReady()

    expect(
      screen.getByText('1. 認証アプリで、次のQRコードを読み取ってください。'),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('img', { name: '認証アプリ登録用のQRコード' }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'QRコードを読み取れない場合は、次のキーを認証アプリに入力してください。',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText('JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP'),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        '2. 認証アプリに表示された6桁のコードを入力してください。',
      ),
    ).toBeInTheDocument()
    expect(codeInput()).toHaveValue('')
    expect(screen.getByRole('button', { name: '有効にする' })).toBeEnabled()
    expect(screen.queryByText('準備しています…')).not.toBeInTheDocument()
  })

  it.each([
    ['500', () => Promise.resolve(response(500))],
    ['通信の失敗', () => Promise.reject(new TypeError('Failed to fetch'))],
  ])(
    '開始が%sなら「登録を開始できませんでした。」と「再試行」を表示し、「再試行」で開始し直す',
    async (_, failure) => {
      vi.mocked(startTwoFactorRegistration).mockImplementationOnce(
        failure as never,
      )
      mockStarted()
      renderDialog()

      expect(
        await screen.findByText('登録を開始できませんでした。'),
      ).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '再試行' }))

      expect(await screen.findByLabelText('認証コード')).toBeInTheDocument()
      expect(startTwoFactorRegistration).toHaveBeenCalledTimes(2)
      expect(
        screen.queryByText('登録を開始できませんでした。'),
      ).not.toBeInTheDocument()
    },
  )

  it('開始が403 REAUTH_REQUIREDなら onReauthRequired を呼ぶ', async () => {
    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { onReauthRequired, onClose } = renderDialog()

    await waitFor(() => expect(onReauthRequired).toHaveBeenCalledTimes(1))
    expect(onClose).not.toHaveBeenCalled()
  })

  it('開始が409 TWO_FACTOR_ALREADY_ENABLEDなら、トーストを表示してアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(
      conflict('TWO_FACTOR_ALREADY_ENABLED'),
    )
    const { onClose, onAccountStale } = renderDialog()

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(mockToastError).toHaveBeenCalledWith(ALREADY_ENABLED)
    expect(onAccountStale).toHaveBeenCalledTimes(1)
  })

  it('開始が409 PASSWORD_REQUIREDなら、トーストを出さずにアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(
      conflict('PASSWORD_REQUIRED'),
    )
    const { onClose, onAccountStale } = renderDialog()

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(onAccountStale).toHaveBeenCalledTimes(1)
    expect(mockToastError).not.toHaveBeenCalled()
  })

  it('開始が401なら、ストアのユーザーを破棄して onUnauthorized を呼ぶ', async () => {
    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(response(401))
    const { onUnauthorized } = renderDialog()

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalledTimes(1))
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('開始の応答を待つ間に閉じたら、応答が返ってもコールバックを呼ばない', async () => {
    const pending = deferred<never>()
    vi.mocked(startTwoFactorRegistration).mockReturnValueOnce(pending.promise)
    const { rerender, onReauthRequired } = renderDialog()

    rerender(
      <TwoFactorEnableDialog
        open={false}
        onClose={vi.fn()}
        onReauthRequired={onReauthRequired}
        onAccountStale={vi.fn()}
        onUnauthorized={vi.fn()}
      />,
    )
    pending.resolve(response(403, { code: 'REAUTH_REQUIRED', message: '' }))
    await pending.promise

    expect(onReauthRequired).not.toHaveBeenCalled()
  })

  it.each([
    {
      label: '200',
      result: () =>
        Promise.resolve(
          response(200, { secret: SECRET, otpauthUri: OTPAUTH_URI }),
        ),
      times: 1,
    },
    {
      label: '500',
      result: () => Promise.resolve(response(500)),
      times: 1,
    },
    {
      label: '通信の失敗',
      result: () => Promise.reject(new TypeError('Failed to fetch')),
      times: 0,
    },
    {
      label: '401',
      result: () => Promise.resolve(response(401)),
      times: 0,
    },
    {
      label: '403 REAUTH_REQUIRED',
      result: () =>
        Promise.resolve(
          response(403, { code: 'REAUTH_REQUIRED', message: '' }),
        ),
      times: 0,
    },
  ])(
    '開始の応答が $label なら、アカウント情報を $times 回取得し直す（SPEC-014。403は本人確認ダイアログを開く側で取り直す）',
    async ({ result, times }) => {
      vi.mocked(startTwoFactorRegistration).mockImplementationOnce(
        result as never,
      )
      const { onAccountStale } = renderDialog()

      await waitFor(() => expect(startTwoFactorRegistration).toHaveBeenCalled())
      await new Promise((r) => setTimeout(r, 0))
      expect(onAccountStale).toHaveBeenCalledTimes(times)
    },
  )

  it('「キャンセル」で onClose を呼ぶ', async () => {
    const { onClose } = await renderReady()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('入力中はEscapeで onClose を呼ぶ', async () => {
    const { onClose } = await renderReady()
    fireEvent.keyDown(codeInput(), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

describe('TwoFactorEnableDialog（有効化の確定）', () => {
  it.each(['', '12345', '1234567', '12a456', '１２３４５６'])(
    '「%s」は6桁の数字でないため送信せず、「6桁の数字を入力してください」を表示する',
    async (code) => {
      await renderReady()
      submit(code)

      expect(await screen.findByText(INVALID_FORMAT)).toBeInTheDocument()
      expect(enableTwoFactorAuthentication).not.toHaveBeenCalled()
    },
  )

  it('前後の空白を除いたコードを送信する', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockReturnValueOnce(
      new Promise(() => {}),
    )
    await renderReady()
    submit(' 123456 ')

    await waitFor(() =>
      expect(enableTwoFactorAuthentication).toHaveBeenCalledWith({
        code: '123456',
      }),
    )
  })

  it('有効にしたら「リカバリーコードを控えてください」に切り替え、アカウント情報を取得し直す', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const { onAccountStale, onClose } = await renderReady()
    submit('123456')

    expect(
      await screen.findByRole('heading', {
        name: 'リカバリーコードを控えてください',
      }),
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').map((el) => el.textContent)).toEqual(
      RECOVERY_CODES,
    )
    expect(screen.queryByLabelText('認証コード')).not.toBeInTheDocument()
    expect(onAccountStale).toHaveBeenCalledTimes(2)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('コードが一致しなければ、入力欄の下にエラーを表示して入力値を消す', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'code', code: 'CODE_MISMATCH', message: '' }],
      }),
    )
    await renderReady()
    submit('123456')

    expect(await screen.findByText(CODE_MISMATCH)).toBeInTheDocument()
    expect(codeInput()).toHaveValue('')
    expect(codeInput()).toHaveAttribute('aria-invalid', 'true')
  })

  it('コードの不一致の表示は、入力を変えると消える', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'code', code: 'CODE_MISMATCH', message: '' }],
      }),
    )
    await renderReady()
    submit('123456')
    await screen.findByText(CODE_MISMATCH)

    fireEvent.change(codeInput(), { target: { value: '6' } })

    expect(screen.queryByText(CODE_MISMATCH)).not.toBeInTheDocument()
  })

  it('コードの不一致の後に打ち直している間は、次の送信まで「6桁の数字を入力してください」を表示しない', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'code', code: 'CODE_MISMATCH', message: '' }],
      }),
    )
    await renderReady()
    submit('123456')
    await screen.findByText(CODE_MISMATCH)

    fireEvent.change(codeInput(), { target: { value: '65' } })
    await new Promise((r) => setTimeout(r, 0))

    expect(screen.queryByText(INVALID_FORMAT)).not.toBeInTheDocument()
  })

  it('登録の有効期限切れ（410）なら、エラーと「QRコードを作り直す」を表示し、押すと登録を開始し直す', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(410, { code: 'GONE', message: '' }),
    )
    await renderReady()
    submit('123456')

    expect(await screen.findByText(EXPIRED)).toBeInTheDocument()
    expect(codeInput()).toHaveValue('123456')

    vi.mocked(startTwoFactorRegistration).mockReturnValueOnce(
      new Promise(() => {}),
    )
    fireEvent.click(screen.getByRole('button', { name: 'QRコードを作り直す' }))

    expect(await screen.findByText('準備しています…')).toBeInTheDocument()
    expect(startTwoFactorRegistration).toHaveBeenCalledTimes(2)
  })

  it('「QRコードを作り直す」で本人確認が期限切れ（403）なら onReauthRequired を呼ぶ', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(410, { code: 'GONE', message: '' }),
    )
    const { onReauthRequired } = await renderReady()
    submit('123456')
    await screen.findByText(EXPIRED)

    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    fireEvent.click(screen.getByRole('button', { name: 'QRコードを作り直す' }))

    await waitFor(() => expect(onReauthRequired).toHaveBeenCalledTimes(1))
  })

  it('コードの不一致では「QRコードを作り直す」を表示しない', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ field: 'code', code: 'CODE_MISMATCH', message: '' }],
      }),
    )
    await renderReady()
    submit('123456')
    await screen.findByText(CODE_MISMATCH)

    expect(
      screen.queryByRole('button', { name: 'QRコードを作り直す' }),
    ).not.toBeInTheDocument()
  })

  it('確定が409 TWO_FACTOR_ALREADY_ENABLEDなら、トーストを表示してアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      conflict('TWO_FACTOR_ALREADY_ENABLED'),
    )
    const { onClose, onAccountStale } = await renderReady()
    submit('123456')

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(mockToastError).toHaveBeenCalledWith(ALREADY_ENABLED)
    expect(onAccountStale).toHaveBeenCalledTimes(2)
  })

  it('確定が401なら、ストアのユーザーを破棄して onUnauthorized を呼ぶ', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(401),
    )
    const { onUnauthorized } = await renderReady()
    submit('123456')

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalledTimes(1))
    expect(useAuthStore.getState().user).toBeNull()
  })

  it.each([
    ['500', () => Promise.resolve(response(500))],
    ['通信の失敗', () => Promise.reject(new TypeError('Failed to fetch'))],
    [
      '知らない400',
      () =>
        Promise.resolve(
          response(400, { code: 'VALIDATION_ERROR', message: '' }),
        ),
    ],
  ])(
    '確定が%sなら「通信に失敗しました。」を表示し、入力値を残す',
    async (_, failure) => {
      vi.mocked(enableTwoFactorAuthentication).mockImplementationOnce(
        failure as never,
      )
      await renderReady()
      submit('123456')

      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
      expect(codeInput()).toHaveValue('123456')
    },
  )

  it.each([
    {
      label: '400 CODE_MISMATCH',
      result: () =>
        Promise.resolve(
          response(400, {
            code: 'VALIDATION_ERROR',
            message: '',
            details: [{ field: 'code', code: 'CODE_MISMATCH', message: '' }],
          }),
        ),
      times: 2,
    },
    {
      label: '410',
      result: () =>
        Promise.resolve(response(410, { code: 'GONE', message: '' })),
      times: 2,
    },
    {
      label: '500',
      result: () => Promise.resolve(response(500)),
      times: 2,
    },
    {
      label: '通信の失敗',
      result: () => Promise.reject(new TypeError('Failed to fetch')),
      times: 1,
    },
    {
      label: '401',
      result: () => Promise.resolve(response(401)),
      times: 1,
    },
  ])(
    '確定の応答が $label なら、開始の200の1回と合わせてアカウント情報を $times 回取得し直す（SPEC-014）',
    async ({ result, times }) => {
      vi.mocked(enableTwoFactorAuthentication).mockImplementationOnce(
        result as never,
      )
      const { onAccountStale } = await renderReady()
      submit('123456')

      await waitFor(() =>
        expect(enableTwoFactorAuthentication).toHaveBeenCalled(),
      )
      await new Promise((r) => setTimeout(r, 0))
      expect(onAccountStale).toHaveBeenCalledTimes(times)
    },
  )

  it('送信中はEscapeでも閉じない', async () => {
    vi.mocked(enableTwoFactorAuthentication).mockReturnValueOnce(
      new Promise(() => {}),
    )
    const { onClose } = await renderReady()
    submit('123456')
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled(),
    )

    fireEvent.keyDown(codeInput(), { key: 'Escape' })

    expect(onClose).not.toHaveBeenCalled()
  })
})

describe('TwoFactorEnableDialog（リカバリーコードの表示）', () => {
  async function renderRecoveryCodes() {
    vi.mocked(enableTwoFactorAuthentication).mockResolvedValueOnce(
      response(200, { recoveryCodes: RECOVERY_CODES }),
    )
    const props = await renderReady()
    submit('123456')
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

  it('閉じて開き直すと、リカバリーコードを表示せずに登録を開始し直す', async () => {
    const { rerender } = await renderRecoveryCodes()
    const props = {
      onClose: vi.fn(),
      onReauthRequired: vi.fn(),
      onAccountStale: vi.fn(),
      onUnauthorized: vi.fn(),
    }
    rerender(<TwoFactorEnableDialog open={false} {...props} />)
    vi.mocked(startTwoFactorRegistration).mockReturnValueOnce(
      new Promise(() => {}),
    )
    rerender(<TwoFactorEnableDialog open {...props} />)

    expect(await screen.findByText('準備しています…')).toBeInTheDocument()
    expect(screen.queryByText(RECOVERY_CODES[0])).not.toBeInTheDocument()
  })
})
