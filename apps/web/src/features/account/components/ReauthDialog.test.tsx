import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  createSSOAuthorization,
  reauthenticateWithPassword,
} from '../../../api/generated'
import { redirectTo } from '../../../lib/redirect'
import { useAuthStore } from '../../../stores/auth'
import type { ReauthOperation } from '../reauth'
import ReauthDialog from './ReauthDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    reauthenticateWithPassword: vi.fn(),
    createSSOAuthorization: vi.fn(),
  }
})

vi.mock('../../../lib/redirect', () => ({ redirectTo: vi.fn() }))

const EXPIRED =
  '本人確認の有効期限が切れました。もう一度本人確認をしてください。'
const PASSWORD_DESCRIPTION = '続けるには、現在のパスワードを入力してください。'
const IDP_DESCRIPTION =
  '続けるには、連携しているIdPで再度ログインしてください。'
const MISMATCH = 'パスワードが正しくありません'
const NETWORK = '通信に失敗しました。もう一度お試しください。'
const START_FAILED =
  'IdPでの本人確認を開始できませんでした。もう一度お試しください。'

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

interface RenderOptions {
  operation?: ReauthOperation | null
  hasPassword?: boolean
  expired?: boolean
}

function renderDialog({
  operation = 'emailChange',
  hasPassword = true,
  expired = false,
}: RenderOptions = {}) {
  const props = {
    onCancel: vi.fn(),
    onReauthenticated: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const view = render(
    <ReauthDialog
      operation={operation}
      hasPassword={hasPassword}
      expired={expired}
      {...props}
    />,
  )
  return { ...props, ...view }
}

function passwordInput() {
  return screen.getByLabelText('パスワード')
}

function submit() {
  fireEvent.click(screen.getByRole('button', { name: '確認' }))
}

function typePassword(value: string) {
  fireEvent.change(passwordInput(), { target: { value } })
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
  window.sessionStorage.clear()
})

describe('ReauthDialog', () => {
  it('操作がnullなら何も表示しない', () => {
    renderDialog({ operation: null })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('期限切れで開いたときだけ、上部に期限切れのメッセージを表示する', () => {
    const { rerender } = renderDialog({ expired: true })
    expect(screen.getByText(EXPIRED)).toBeInTheDocument()
    rerender(
      <ReauthDialog
        operation="emailChange"
        hasPassword
        expired={false}
        onCancel={vi.fn()}
        onReauthenticated={vi.fn()}
        onAccountStale={vi.fn()}
        onUnauthorized={vi.fn()}
      />,
    )
    expect(screen.queryByText(EXPIRED)).not.toBeInTheDocument()
  })

  it('「キャンセル」でonCancelを呼ぶ', () => {
    const { onCancel } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onCancel).toHaveBeenCalled()
  })

  it('Escapeで閉じるとonCancelを呼ぶ', () => {
    const { onCancel } = renderDialog()
    fireEvent.keyDown(passwordInput(), { key: 'Escape' })
    expect(onCancel).toHaveBeenCalled()
  })

  it('送信中はEscapeでも閉じない', async () => {
    const pending = deferred<never>()
    vi.mocked(reauthenticateWithPassword).mockReturnValueOnce(pending.promise)
    const { onCancel } = renderDialog()
    typePassword('secret-pass')
    submit()
    await waitFor(() => expect(reauthenticateWithPassword).toHaveBeenCalled())
    fireEvent.keyDown(passwordInput(), { key: 'Escape' })
    expect(onCancel).not.toHaveBeenCalled()
  })

  describe('パスワードを持つユーザー', () => {
    it('見出し・本文・パスワード入力欄・「確認」を表示する', () => {
      renderDialog()
      expect(
        screen.getByRole('heading', { name: '本人確認' }),
      ).toBeInTheDocument()
      expect(screen.getByText(PASSWORD_DESCRIPTION)).toBeInTheDocument()
      expect(passwordInput()).toHaveAttribute('type', 'password')
      expect(screen.getByRole('button', { name: '確認' })).toBeInTheDocument()
      expect(
        screen.queryByRole('button', { name: 'IdPで本人確認' }),
      ).not.toBeInTheDocument()
    })

    it('空のまま「確認」を押すと、送信せずに入力を求める', async () => {
      renderDialog()
      submit()
      expect(
        await screen.findByText('パスワードを入力してください'),
      ).toBeInTheDocument()
      expect(reauthenticateWithPassword).not.toHaveBeenCalled()
    })

    it('パスワードが一致すればonReauthenticatedを呼ぶ', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(response(204))
      const { onReauthenticated } = renderDialog()
      typePassword('secret-pass')
      submit()
      await waitFor(() => expect(onReauthenticated).toHaveBeenCalled())
      expect(reauthenticateWithPassword).toHaveBeenCalledWith({
        password: 'secret-pass',
      })
    })

    it('PASSWORD_MISMATCHなら「パスワードが正しくありません」を表示し、入力を消す', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(400, {
          code: 'VALIDATION_ERROR',
          message: 'Validation failed',
          details: [
            { field: 'password', code: 'PASSWORD_MISMATCH', message: '' },
          ],
        }),
      )
      const { onReauthenticated } = renderDialog()
      typePassword('wrong-pass')
      submit()
      expect(await screen.findByText(MISMATCH)).toBeInTheDocument()
      expect(passwordInput()).toHaveValue('')
      expect(onReauthenticated).not.toHaveBeenCalled()
    })

    it('入力し直すと「パスワードが正しくありません」を消す', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(400, {
          code: 'VALIDATION_ERROR',
          message: '',
          details: [
            { field: 'password', code: 'PASSWORD_MISMATCH', message: '' },
          ],
        }),
      )
      renderDialog()
      typePassword('wrong-pass')
      submit()
      await screen.findByText(MISMATCH)
      typePassword('a')
      expect(screen.queryByText(MISMATCH)).not.toBeInTheDocument()
    })

    it('500なら「通信に失敗しました」を表示し、入力を残す', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: '' }),
      )
      renderDialog()
      typePassword('secret-pass')
      submit()
      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
      expect(passwordInput()).toHaveValue('secret-pass')
    })

    it('通信に失敗したら「通信に失敗しました」を表示し、入力を残す', async () => {
      vi.mocked(reauthenticateWithPassword).mockRejectedValueOnce(
        new TypeError('Failed to fetch'),
      )
      renderDialog()
      typePassword('secret-pass')
      submit()
      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
      expect(passwordInput()).toHaveValue('secret-pass')
    })

    it('PASSWORD_MISMATCHのない400なら「通信に失敗しました」を表示する', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(400, { code: 'VALIDATION_ERROR', message: '' }),
      )
      renderDialog()
      typePassword('secret-pass')
      submit()
      expect(await screen.findByText(NETWORK)).toBeInTheDocument()
    })

    it('PASSWORD_NOT_SETならonAccountStaleを呼ぶ', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(409, {
          code: 'CONFLICT',
          message: '',
          details: [{ field: '', code: 'PASSWORD_NOT_SET', message: '' }],
        }),
      )
      const { onAccountStale } = renderDialog()
      typePassword('secret-pass')
      submit()
      await waitFor(() => expect(onAccountStale).toHaveBeenCalled())
      expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
    })

    it('401ならログイン中のユーザーを消してonUnauthorizedを呼ぶ', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: '' }),
      )
      const { onUnauthorized } = renderDialog()
      typePassword('secret-pass')
      submit()
      await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
      expect(useAuthStore.getState().user).toBeNull()
    })

    it('閉じて開き直すと、入力とエラーを消す', async () => {
      vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: '' }),
      )
      const props = {
        hasPassword: true,
        expired: false,
        onCancel: vi.fn(),
        onReauthenticated: vi.fn(),
        onAccountStale: vi.fn(),
        onUnauthorized: vi.fn(),
      }
      const { rerender } = render(
        <ReauthDialog operation="emailChange" {...props} />,
      )
      typePassword('secret-pass')
      submit()
      await screen.findByText(NETWORK)
      rerender(<ReauthDialog operation={null} {...props} />)
      rerender(<ReauthDialog operation="emailChange" {...props} />)
      await waitFor(() => expect(passwordInput()).toHaveValue(''))
      expect(screen.queryByText(NETWORK)).not.toBeInTheDocument()
    })
  })

  describe('パスワードを持たないユーザー', () => {
    function idpButton() {
      return screen.getByRole('button', { name: /IdP/ })
    }

    it('見出し・本文・「IdPで本人確認」を表示し、パスワード入力欄は表示しない', () => {
      renderDialog({ hasPassword: false })
      expect(
        screen.getByRole('heading', { name: '本人確認' }),
      ).toBeInTheDocument()
      expect(screen.getByText(IDP_DESCRIPTION)).toBeInTheDocument()
      expect(idpButton()).toHaveTextContent('IdPで本人確認')
      expect(screen.queryByLabelText('パスワード')).not.toBeInTheDocument()
    })

    it('クリックするとボタンを無効にして「IdPへ移動しています…」を表示する', async () => {
      const pending = deferred<never>()
      vi.mocked(createSSOAuthorization).mockReturnValueOnce(pending.promise)
      renderDialog({ hasPassword: false })
      fireEvent.click(idpButton())
      expect(idpButton()).toBeDisabled()
      expect(idpButton()).toHaveTextContent('IdPへ移動しています…')
      expect(createSSOAuthorization).toHaveBeenCalledWith('mock', {
        purpose: 'reauth',
      })
    })

    it('作成に成功したら、用途と操作の種類を保存してからIdPへ遷移する', async () => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
        response(200, { authorizationUrl: 'https://idp.example/authorize' }),
      )
      let storedAtRedirect: (string | null)[] = []
      vi.mocked(redirectTo).mockImplementationOnce(() => {
        storedAtRedirect = [
          window.sessionStorage.getItem('reauth.purpose'),
          window.sessionStorage.getItem('reauth.operation'),
        ]
      })
      renderDialog({ hasPassword: false, operation: 'withdrawal' })
      fireEvent.click(idpButton())
      await waitFor(() =>
        expect(redirectTo).toHaveBeenCalledWith(
          'https://idp.example/authorize',
        ),
      )
      expect(idpButton()).toBeDisabled()
      expect(storedAtRedirect).toEqual(['reauth', 'withdrawal'])
    })

    it.each([
      ['502', () => Promise.resolve(response(502, { code: 'IDP_ERROR' }))],
      ['500', () => Promise.resolve(response(500, { code: 'INTERNAL_ERROR' }))],
      [
        '429',
        () => Promise.resolve(response(429, { code: 'TOO_MANY_REQUESTS' })),
      ],
      ['通信失敗', () => Promise.reject(new TypeError('Failed to fetch'))],
    ])(
      '%sなら保存せず、ボタンを有効に戻して開始失敗を表示する',
      async (_, result) => {
        vi.mocked(createSSOAuthorization).mockImplementationOnce(result)
        renderDialog({ hasPassword: false })
        fireEvent.click(idpButton())
        expect(await screen.findByText(START_FAILED)).toBeInTheDocument()
        expect(idpButton()).toBeEnabled()
        expect(idpButton()).toHaveTextContent('IdPで本人確認')
        expect(window.sessionStorage.getItem('reauth.purpose')).toBeNull()
        expect(window.sessionStorage.getItem('reauth.operation')).toBeNull()
        expect(redirectTo).not.toHaveBeenCalled()
      },
    )

    it('PASSWORD_SETなら保存せず、onAccountStaleを呼ぶ', async () => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
        response(409, {
          code: 'CONFLICT',
          message: '',
          details: [{ field: '', code: 'PASSWORD_SET', message: '' }],
        }),
      )
      const { onAccountStale } = renderDialog({ hasPassword: false })
      fireEvent.click(idpButton())
      await waitFor(() => expect(onAccountStale).toHaveBeenCalled())
      expect(window.sessionStorage.getItem('reauth.purpose')).toBeNull()
      expect(screen.queryByText(START_FAILED)).not.toBeInTheDocument()
      expect(idpButton()).toBeEnabled()
    })

    it('401ならログイン中のユーザーを消してonUnauthorizedを呼ぶ', async () => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: '' }),
      )
      const { onUnauthorized } = renderDialog({ hasPassword: false })
      fireEvent.click(idpButton())
      await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
      expect(useAuthStore.getState().user).toBeNull()
      expect(window.sessionStorage.getItem('reauth.purpose')).toBeNull()
    })

    it('IdPへ遷移している間はEscapeでも閉じない', async () => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
        response(200, { authorizationUrl: 'https://idp.example/authorize' }),
      )
      const { onCancel } = renderDialog({ hasPassword: false })
      fireEvent.click(idpButton())
      await waitFor(() => expect(redirectTo).toHaveBeenCalled())
      fireEvent.keyDown(idpButton(), { key: 'Escape' })
      expect(onCancel).not.toHaveBeenCalled()
    })

    it('IdPの画面からブラウザの戻るで帰ったら、ボタンを有効に戻す', async () => {
      vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
        response(200, { authorizationUrl: 'https://idp.example/authorize' }),
      )
      renderDialog({ hasPassword: false })
      fireEvent.click(idpButton())
      await waitFor(() => expect(redirectTo).toHaveBeenCalled())
      act(() => {
        const event = new Event('pageshow') as PageTransitionEvent
        Object.defineProperty(event, 'persisted', { value: true })
        window.dispatchEvent(event)
      })
      expect(idpButton()).toBeEnabled()
    })
  })
})
