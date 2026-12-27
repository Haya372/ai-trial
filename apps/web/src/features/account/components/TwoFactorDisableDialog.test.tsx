import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  type AccountResponseSessionIssuedVia,
  disableTwoFactorAuthentication,
} from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import TwoFactorDisableDialog from './TwoFactorDisableDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, disableTwoFactorAuthentication: vi.fn() }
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

const TITLE = '2要素認証を無効にしますか？'
const DESCRIPTION = '無効にすると、ログイン時にパスワードだけで本人確認します。'
const SSO_NOTE = 'SSOでログインしているため、パスワードだけで無効にできます。'
const PASSWORD_LABEL = 'パスワード'
const CODE_LABEL = '認証アプリのコード、またはリカバリーコード'
const SUBMIT = '無効にする'
const MISMATCH = 'パスワードまたはコードが正しくありません'
const SSO_MISMATCH = 'パスワードが正しくありません'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const NOT_ENABLED = '2要素認証はすでに無効です。'

function response(status: number, data: unknown = null) {
  return { status, data, headers: new Headers() } as never
}

const MISMATCH_RESPONSE = response(400, {
  code: 'VALIDATION_ERROR',
  message: '',
  details: [{ field: '', code: 'PASSWORD_OR_CODE_MISMATCH', message: '' }],
})

function renderDialog(
  sessionIssuedVia: AccountResponseSessionIssuedVia = 'password',
  open = true,
) {
  const props = {
    onClose: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const result = render(
    <TwoFactorDisableDialog
      open={open}
      sessionIssuedVia={sessionIssuedVia}
      {...props}
    />,
  )
  return { ...props, ...result }
}

function passwordInput() {
  return screen.getByLabelText(PASSWORD_LABEL) as HTMLInputElement
}

function codeInput() {
  return screen.getByLabelText(CODE_LABEL) as HTMLInputElement
}

function fill(password: string, code?: string) {
  fireEvent.change(passwordInput(), { target: { value: password } })
  if (code !== undefined) {
    fireEvent.change(codeInput(), { target: { value: code } })
  }
}

function submit() {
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

describe('TwoFactorDisableDialog（表示）', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog('password', false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('パスワードで発行したセッションでは、パスワードとコードの入力欄を表示する', () => {
    renderDialog('password')

    expect(screen.getByRole('heading', { name: TITLE })).toBeInTheDocument()
    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument()
    expect(passwordInput()).toHaveAttribute('type', 'password')
    expect(codeInput()).toBeInTheDocument()
    expect(screen.queryByText(SSO_NOTE)).not.toBeInTheDocument()
  })

  it('SSOで発行したセッションでは、コードの入力欄を表示せず、パスワードだけで無効にできる旨を表示する', () => {
    renderDialog('sso')

    expect(passwordInput()).toBeInTheDocument()
    expect(screen.queryByLabelText(CODE_LABEL)).not.toBeInTheDocument()
    expect(screen.getByText(SSO_NOTE)).toBeInTheDocument()
  })

  it('「無効にする」ボタンを破壊的な操作の色で表示する', () => {
    renderDialog('password')
    // The base class also mentions destructive (aria-invalid), so check a class
    // that only the destructive variant adds.
    expect(screen.getByRole('button', { name: SUBMIT })).toHaveClass(
      'bg-destructive/10',
    )
  })

  it('「キャンセル」で onClose を呼ぶ', () => {
    const { onClose } = renderDialog('password')
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

describe('TwoFactorDisableDialog（入力の検証）', () => {
  it('パスワードが空なら送信せず、「パスワードを入力してください」を表示する', async () => {
    renderDialog('password')
    fill('', '123456')
    submit()

    expect(
      await screen.findByText('パスワードを入力してください'),
    ).toBeInTheDocument()
    expect(disableTwoFactorAuthentication).not.toHaveBeenCalled()
  })

  it.each(['', '   '])(
    'コードが「%s」なら送信せず、「コードを入力してください」を表示する',
    async (code) => {
      renderDialog('password')
      fill('Passw0rd!', code)
      submit()

      expect(
        await screen.findByText('コードを入力してください'),
      ).toBeInTheDocument()
      expect(disableTwoFactorAuthentication).not.toHaveBeenCalled()
    },
  )

  it('6桁の数字でないコードも、リカバリーコードとして送信する', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(204),
    )
    renderDialog('password')
    fill('Passw0rd!', 'abcde-fghjk')
    submit()

    await waitFor(() =>
      expect(disableTwoFactorAuthentication).toHaveBeenCalledWith({
        password: 'Passw0rd!',
        code: 'abcde-fghjk',
      }),
    )
  })

  it('前後の空白を除いたコードと、そのままのパスワードを送信する', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(204),
    )
    renderDialog('password')
    fill(' Passw0rd! ', ' 123456 ')
    submit()

    await waitFor(() =>
      expect(disableTwoFactorAuthentication).toHaveBeenCalledWith({
        password: ' Passw0rd! ',
        code: '123456',
      }),
    )
  })

  it('SSOで発行したセッションでは、パスワードだけを送信する', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(204),
    )
    renderDialog('sso')
    fill('Passw0rd!')
    submit()

    await waitFor(() =>
      expect(disableTwoFactorAuthentication).toHaveBeenCalledWith({
        password: 'Passw0rd!',
      }),
    )
  })
})

describe('TwoFactorDisableDialog（応答）', () => {
  it('無効にしたら、トーストを表示してアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(204),
    )
    const { onClose, onAccountStale } = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(mockToastSuccess).toHaveBeenCalledWith('2要素認証を無効にしました')
    expect(onAccountStale).toHaveBeenCalledTimes(1)
  })

  it('一致しなければ「パスワードまたはコードが正しくありません」を表示し、パスワードとコードの入力値を消す', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    const { onClose, onAccountStale } = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()

    expect(await screen.findByRole('alert')).toHaveTextContent(MISMATCH)
    expect(passwordInput()).toHaveValue('')
    expect(codeInput()).toHaveValue('')
    expect(onAccountStale).toHaveBeenCalledTimes(1)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('不一致のとき、パスワード欄とコード欄のどちらからも不一致の理由を読める', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()
    await screen.findByRole('alert')

    expect(passwordInput()).toHaveAccessibleDescription(MISMATCH)
    expect(codeInput()).toHaveAccessibleDescription(MISMATCH)
  })

  it('SSOで発行したセッションで不一致のとき、パスワード欄から不一致の理由を読める', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    renderDialog('sso')
    fill('Passw0rd!')
    submit()
    await screen.findByRole('alert')

    expect(passwordInput()).toHaveAccessibleDescription(SSO_MISMATCH)
  })

  it('SSOで発行したセッションで一致しなければ「パスワードが正しくありません」を表示し、パスワードの入力値を消す', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    renderDialog('sso')
    fill('Passw0rd!')
    submit()

    expect(await screen.findByRole('alert')).toHaveTextContent(SSO_MISMATCH)
    expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
    expect(passwordInput()).toHaveValue('')
  })

  it.each([
    ['パスワード', () => passwordInput()],
    ['コード', () => codeInput()],
  ])('不一致の表示は、%sの入力を変えると消える', async (_, input) => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()
    await screen.findByText(MISMATCH)

    fireEvent.change(input(), { target: { value: 'x' } })

    expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
  })

  it('409 TWO_FACTOR_NOT_ENABLEDなら、トーストを表示してアカウント情報を取得し直し、ダイアログを閉じる', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'TWO_FACTOR_NOT_ENABLED', message: '' }],
      }),
    )
    const { onClose, onAccountStale } = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(mockToastError).toHaveBeenCalledWith(NOT_ENABLED)
    expect(onAccountStale).toHaveBeenCalledTimes(1)
    expect(mockToastSuccess).not.toHaveBeenCalled()
  })

  it('401なら、ストアのユーザーを破棄して onUnauthorized を呼び、アカウント情報は取得し直さない', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(401),
    )
    const { onUnauthorized, onAccountStale } = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()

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
    [
      '知らない409',
      () => Promise.resolve(response(409, { code: 'CONFLICT', message: '' })),
    ],
  ])(
    '%sなら「通信に失敗しました。」を表示し、入力値を残す',
    async (_, failure) => {
      vi.mocked(disableTwoFactorAuthentication).mockImplementationOnce(
        failure as never,
      )
      const { onClose } = renderDialog('password')
      fill('Passw0rd!', '123456')
      submit()

      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
      expect(passwordInput()).toHaveValue('Passw0rd!')
      expect(codeInput()).toHaveValue('123456')
      expect(onClose).not.toHaveBeenCalled()
    },
  )

  it('通信失敗の後、入力の検証で止まった送信では通信失敗の表示を消す', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      response(500),
    )
    renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()
    await screen.findByText(NETWORK)

    fill('', '123456')
    submit()

    await screen.findByText('パスワードを入力してください')
    expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
  })

  it('送信中はEscapeでも閉じない', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockReturnValueOnce(
      new Promise(() => {}),
    )
    const { onClose } = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled(),
    )

    fireEvent.keyDown(passwordInput(), { key: 'Escape' })

    expect(onClose).not.toHaveBeenCalled()
  })

  it('入力中はEscapeで onClose を呼ぶ', () => {
    const { onClose } = renderDialog('password')
    fireEvent.keyDown(passwordInput(), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

describe('TwoFactorDisableDialog（閉じるアニメーション中）', () => {
  beforeEach(() => {
    // jsdom has no getAnimations, so Base UI unmounts the popup at once. Stub
    // an exit animation that never ends to keep it mounted, as a browser does
    // while the dialog fades out.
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

  function reopen({
    rerender,
    onClose,
    onAccountStale,
    onUnauthorized,
  }: ReturnType<typeof renderDialog>) {
    const props = { onClose, onAccountStale, onUnauthorized }
    rerender(
      <TwoFactorDisableDialog
        open={false}
        sessionIssuedVia="password"
        {...props}
      />,
    )
    rerender(
      <TwoFactorDisableDialog open sessionIssuedVia="password" {...props} />,
    )
  }

  it('閉じるアニメーションの間は、閉じる直前の中身を表示したまま消える', () => {
    const { rerender, onClose, onAccountStale, onUnauthorized } =
      renderDialog('password')
    const props = { onClose, onAccountStale, onUnauthorized }
    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument()

    rerender(
      <TwoFactorDisableDialog
        open={false}
        sessionIssuedVia="password"
        {...props}
      />,
    )

    expect(screen.getByText(DESCRIPTION)).toBeInTheDocument()
    expect(passwordInput()).toBeInTheDocument()
    expect(screen.getByRole('button', { name: SUBMIT })).toBeInTheDocument()
  })

  it('閉じた直後に開き直すと、入力値を残さない', () => {
    const rendered = renderDialog('password')
    fill('Passw0rd!', '123456')

    reopen(rendered)

    expect(passwordInput()).toHaveValue('')
    expect(codeInput()).toHaveValue('')
  })

  it('閉じた直後に開き直すと、不一致の表示を残さない', async () => {
    vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
      MISMATCH_RESPONSE,
    )
    const rendered = renderDialog('password')
    fill('Passw0rd!', '123456')
    submit()
    await screen.findByText(MISMATCH)

    reopen(rendered)

    expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
  })
})
