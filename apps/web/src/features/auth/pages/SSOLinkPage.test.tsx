import {
  focusManager,
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18n from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  cancelSSOLink,
  completeSSOLink,
  getCurrentSSOLink,
} from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import SSOLinkPage from './SSOLinkPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    getCurrentSSOLink: vi.fn(),
    completeSSOLink: vi.fn(),
    cancelSSOLink: vi.fn(),
  }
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

const EMAIL = 'alice@example.com'
const user = {
  id: '00000000-0000-4000-8000-000000000001',
  email: EMAIL,
  displayName: 'Alice',
}
const EXPIRED_MESSAGE =
  '連携の有効期限が切れました。もう一度「SSOでログイン」からやり直してください。'
const NETWORK_MESSAGE = '通信に失敗しました。もう一度お試しください。'
const MISMATCH_MESSAGE = 'パスワードが正しくありません'
const CODE_MISMATCH_MESSAGE = 'パスワードまたはコードが正しくありません'
const TWO_FACTOR_GUIDE =
  '2要素認証が有効です。認証アプリに表示されている6桁のコードも入力してください。'
const TWO_FACTOR_ENABLED_NOTICE =
  '2要素認証が有効になりました。認証アプリのコードも入力してください。'
const TWO_FACTOR_REQUIRED_RESPONSE = response(400, {
  code: 'VALIDATION_ERROR',
  message: 'x',
  details: [{ field: 'code', code: 'TWO_FACTOR_REQUIRED', message: 'x' }],
})

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage(queryClient = new QueryClient()) {
  const onLinked = vi.fn()
  const onCancelled = vi.fn()
  render(<SSOLinkPage onLinked={onLinked} onCancelled={onCancelled} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
  return { onLinked, onCancelled }
}

async function renderReadyPage(
  queryClient?: QueryClient,
  twoFactorEnabled = false,
) {
  vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
    response(200, { email: EMAIL, twoFactorEnabled }),
  )
  const handlers = renderPage(queryClient)
  await screen.findByRole('heading', { name: '既存のアカウントと連携' })
  return handlers
}

function passwordInput() {
  return screen.getByLabelText('パスワード') as HTMLInputElement
}

function codeInput() {
  return screen.getByLabelText('認証コード') as HTMLInputElement
}

function submit(password: string) {
  fireEvent.change(passwordInput(), { target: { value: password } })
  fireEvent.click(screen.getByRole('button', { name: '連携してログイン' }))
}

function submitWithCode(password: string, code: string) {
  fireEvent.change(codeInput(), { target: { value: code } })
  submit(password)
}

function expectBackToLoginLink() {
  expect(
    screen.getByRole('link', { name: 'ログイン画面へ戻る' }),
  ).toHaveAttribute('href', '/login')
}

beforeEach(() => {
  useAuthStore.getState().clearUser()
})

afterEach(() => {
  vi.clearAllMocks()
  focusManager.setFocused(undefined)
  onlineManager.setOnline(true)
})

describe('SSOLinkPage', () => {
  describe('表示時', () => {
    it('連携待ちが有効なら、見出し・メールアドレスを含む本文・入力欄・ボタンを表示する', async () => {
      await renderReadyPage()
      expect(
        screen.getByText(
          `${EMAIL} のアカウントがすでに登録されています。このアカウントのパスワードを入力すると、IdPのアカウントを連携してログインします。`,
        ),
      ).toBeInTheDocument()
      expect(passwordInput()).toHaveAttribute('type', 'password')
      expect(
        screen.getByRole('button', { name: '連携してログイン' }),
      ).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: 'キャンセル' }),
      ).toBeInTheDocument()
      expect(screen.queryByLabelText('認証コード')).not.toBeInTheDocument()
      expect(screen.queryByText(TWO_FACTOR_GUIDE)).not.toBeInTheDocument()
    })

    it('連携待ちが無効（410）なら、期限切れの表示とログイン画面へ戻るリンクを表示する', async () => {
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(410, { code: 'GONE', message: 'gone' }),
      )
      renderPage()
      expect(await screen.findByText(EXPIRED_MESSAGE)).toBeInTheDocument()
      expectBackToLoginLink()
      expect(screen.queryByLabelText('パスワード')).not.toBeInTheDocument()
    })

    it('取得が500なら、通信失敗の表示とログイン画面へ戻るリンクを表示する', async () => {
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: 'x' }),
      )
      renderPage()
      expect(await screen.findByText(NETWORK_MESSAGE)).toBeInTheDocument()
      expectBackToLoginLink()
    })

    it('通信に失敗したら、通信失敗の表示をする', async () => {
      vi.mocked(getCurrentSSOLink).mockRejectedValueOnce(new TypeError('x'))
      renderPage()
      expect(await screen.findByText(NETWORK_MESSAGE)).toBeInTheDocument()
    })

    it.each([
      [
        'ウィンドウにフォーカスが戻った',
        () => {
          focusManager.setFocused(false)
          focusManager.setFocused(true)
        },
      ],
      [
        '通信が回復した',
        () => {
          onlineManager.setOnline(false)
          onlineManager.setOnline(true)
        },
      ],
    ])(
      '%sときに連携待ちを取り直さず、入力中のフォームを表示し続ける',
      async (_, trigger) => {
        await renderReadyPage()
        fireEvent.change(passwordInput(), { target: { value: 'Password1!' } })
        // TanStack Query batches the focus/online notification with a
        // setTimeout(0), so one macrotask is enough for a refetch to call
        // queryFn. Checking the call count does not depend on how long the
        // refetch would take to fail and re-render.
        await act(async () => {
          trigger()
          await new Promise((r) => setTimeout(r, 0))
        })
        expect(getCurrentSSOLink).toHaveBeenCalledTimes(1)
        expect(passwordInput().value).toBe('Password1!')
      },
    )
  })

  describe('連携してログイン', () => {
    it('パスワードが空なら送信せず、エラーを表示する', async () => {
      await renderReadyPage()
      submit('')
      expect(
        await screen.findByText('パスワードを入力してください'),
      ).toBeInTheDocument()
      expect(completeSSOLink).not.toHaveBeenCalled()
    })

    it('成功したら、ユーザーを保存してキャッシュを消し、onLinked を呼ぶ', async () => {
      const queryClient = new QueryClient()
      queryClient.setQueryData(['stale'], 1)
      const { onLinked } = await renderReadyPage(queryClient)
      vi.mocked(completeSSOLink).mockResolvedValueOnce(response(200, user))
      submit('Password1!')
      await waitFor(() => expect(onLinked).toHaveBeenCalledTimes(1))
      expect(completeSSOLink).toHaveBeenCalledWith({ password: 'Password1!' })
      expect(useAuthStore.getState().user).toEqual(user)
      expect(queryClient.getQueryData(['stale'])).toBeUndefined()
    })

    it('パスワード不一致（401）なら、エラーを表示して入力を消す', async () => {
      const { onLinked } = await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submit('wrong')
      expect(await screen.findByText(MISMATCH_MESSAGE)).toBeInTheDocument()
      expect(passwordInput().value).toBe('')
      expect(onLinked).not.toHaveBeenCalled()
    })

    it('不一致のエラーは、言語を切り替えても切り替え後の言語で表示し続ける', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submit('wrong')
      await screen.findByText(MISMATCH_MESSAGE)
      await act(async () => {
        await i18n.changeLanguage('en')
      })
      expect(
        await screen.findByText('The password is incorrect'),
      ).toBeInTheDocument()
      expect(screen.queryByText('Password is required')).not.toBeInTheDocument()
    })

    it('通信失敗のエラーは、言語を切り替えても切り替え後の言語で表示し続ける', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockRejectedValueOnce(new TypeError('x'))
      submit('Password1!')
      await screen.findByText(NETWORK_MESSAGE)
      await act(async () => {
        await i18n.changeLanguage('en')
      })
      expect(
        await screen.findByText('Communication failed. Please try again.'),
      ).toBeInTheDocument()
    })

    it('サーバーのエラーは、パスワードを入力し直すと消える', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submit('wrong')
      await screen.findByText(MISMATCH_MESSAGE)
      fireEvent.change(passwordInput(), { target: { value: 'a' } })
      await waitFor(() =>
        expect(screen.queryByText(MISMATCH_MESSAGE)).not.toBeInTheDocument(),
      )
    })

    it('不一致の後に空のまま送信したら、空のエラーを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submit('wrong')
      await screen.findByText(MISMATCH_MESSAGE)
      fireEvent.click(screen.getByRole('button', { name: '連携してログイン' }))
      expect(
        await screen.findByText('パスワードを入力してください'),
      ).toBeInTheDocument()
      expect(screen.queryByText(MISMATCH_MESSAGE)).not.toBeInTheDocument()
      expect(completeSSOLink).toHaveBeenCalledTimes(1)
    })

    it('期限切れ（410）なら、期限切れの表示とログイン画面へ戻るリンクを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(410, { code: 'GONE', message: 'x' }),
      )
      submit('Password1!')
      expect(await screen.findByText(EXPIRED_MESSAGE)).toBeInTheDocument()
      expectBackToLoginLink()
      expect(screen.queryByLabelText('パスワード')).not.toBeInTheDocument()
    })

    it('別のアカウントに連携済み（409）なら、別の方法でのログインを案内する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(409, {
          code: 'CONFLICT',
          message: 'x',
          details: [{ code: 'SSO_EMAIL_ANOTHER_METHOD' }],
        }),
      )
      submit('Password1!')
      expect(
        await screen.findByText(
          'このメールアドレスのアカウントには、別の方法でログインしてください。',
        ),
      ).toBeInTheDocument()
      expectBackToLoginLink()
    })

    it('500なら、入力を保持して通信失敗のエラーを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: 'x' }),
      )
      submit('Password1!')
      expect(await screen.findByText(NETWORK_MESSAGE)).toBeInTheDocument()
      expect(passwordInput().value).toBe('Password1!')
    })

    it('通信に失敗したら、入力を保持して通信失敗のエラーを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockRejectedValueOnce(new TypeError('x'))
      submit('Password1!')
      expect(await screen.findByText(NETWORK_MESSAGE)).toBeInTheDocument()
      expect(passwordInput().value).toBe('Password1!')
    })
  })

  describe('連携先の2要素認証が有効なとき', () => {
    it('パスワード欄の下に案内文と認証コード入力欄を表示する', async () => {
      await renderReadyPage(undefined, true)
      expect(screen.getByText(TWO_FACTOR_GUIDE)).toBeInTheDocument()
      expect(codeInput()).toHaveAttribute('autocomplete', 'one-time-code')
      expect(codeInput()).toHaveAttribute('inputmode', 'numeric')
      expect(
        passwordInput().compareDocumentPosition(codeInput()) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy()
    })

    it('コードが空なら送信せず、エラーを表示する', async () => {
      await renderReadyPage(undefined, true)
      submitWithCode('Password1!', '')
      expect(
        await screen.findByText('コードを入力してください'),
      ).toBeInTheDocument()
      expect(completeSSOLink).not.toHaveBeenCalled()
    })

    it.each(['12345', '1234567', 'abcdef'])(
      'コードが6桁の数字でない（%s）なら送信せず、エラーを表示する',
      async (code) => {
        await renderReadyPage(undefined, true)
        submitWithCode('Password1!', code)
        expect(
          await screen.findByText('6桁の数字を入力してください'),
        ).toBeInTheDocument()
        expect(completeSSOLink).not.toHaveBeenCalled()
      },
    )

    it('成功したら、前後の空白を除いたコードをパスワードと一緒に送る', async () => {
      const { onLinked } = await renderReadyPage(undefined, true)
      vi.mocked(completeSSOLink).mockResolvedValueOnce(response(200, user))
      submitWithCode('Password1!', ' 123456 ')
      await waitFor(() => expect(onLinked).toHaveBeenCalledTimes(1))
      expect(completeSSOLink).toHaveBeenCalledWith({
        password: 'Password1!',
        code: '123456',
      })
    })

    it('401なら、パスワードまたはコードの誤りを表示し、パスワードとコードを消す', async () => {
      await renderReadyPage(undefined, true)
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submitWithCode('wrong', '123456')
      expect(await screen.findByText(CODE_MISMATCH_MESSAGE)).toBeInTheDocument()
      expect(screen.queryByText(MISMATCH_MESSAGE)).not.toBeInTheDocument()
      expect(passwordInput().value).toBe('')
      expect(codeInput().value).toBe('')
    })

    it('通信に失敗したら、パスワード欄の下に通信失敗のエラーを表示し、入力を保持する', async () => {
      await renderReadyPage(undefined, true)
      vi.mocked(completeSSOLink).mockRejectedValueOnce(new TypeError('x'))
      submitWithCode('Password1!', '123456')
      const message = await screen.findByText(NETWORK_MESSAGE)
      expect(
        passwordInput().compareDocumentPosition(message) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy()
      expect(
        message.compareDocumentPosition(codeInput()) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy()
      expect(passwordInput().value).toBe('Password1!')
      expect(codeInput().value).toBe('123456')
    })

    it('コードを入力し直すと、サーバーのエラーが消える', async () => {
      await renderReadyPage(undefined, true)
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        response(401, { code: 'UNAUTHORIZED', message: 'x' }),
      )
      submitWithCode('wrong', '123456')
      await screen.findByText(CODE_MISMATCH_MESSAGE)
      fireEvent.change(codeInput(), { target: { value: '1' } })
      await waitFor(() =>
        expect(
          screen.queryByText(CODE_MISMATCH_MESSAGE),
        ).not.toBeInTheDocument(),
      )
    })
  })

  describe('表示後に連携先の2要素認証が有効になったとき（400 TWO_FACTOR_REQUIRED）', () => {
    it('連携待ちを取得し直して認証コード入力欄と案内を表示し、パスワードを残す', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        TWO_FACTOR_REQUIRED_RESPONSE,
      )
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(200, { email: EMAIL, twoFactorEnabled: true }),
      )
      submit('Password1!')
      expect(
        await screen.findByText(TWO_FACTOR_ENABLED_NOTICE),
      ).toBeInTheDocument()
      expect(getCurrentSSOLink).toHaveBeenCalledTimes(2)
      expect(codeInput().value).toBe('')
      expect(passwordInput().value).toBe('Password1!')
    })

    it('コードを入力して送信し直すと、コード付きで送り、案内を消す', async () => {
      const { onLinked } = await renderReadyPage()
      vi.mocked(completeSSOLink)
        .mockResolvedValueOnce(TWO_FACTOR_REQUIRED_RESPONSE)
        .mockResolvedValueOnce(
          response(401, { code: 'UNAUTHORIZED', message: 'x' }),
        )
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(200, { email: EMAIL, twoFactorEnabled: true }),
      )
      submit('Password1!')
      await screen.findByText(TWO_FACTOR_ENABLED_NOTICE)
      submitWithCode('Password1!', '123456')
      expect(await screen.findByText(CODE_MISMATCH_MESSAGE)).toBeInTheDocument()
      expect(completeSSOLink).toHaveBeenLastCalledWith({
        password: 'Password1!',
        code: '123456',
      })
      expect(
        screen.queryByText(TWO_FACTOR_ENABLED_NOTICE),
      ).not.toBeInTheDocument()
      expect(onLinked).not.toHaveBeenCalled()
    })

    it('コード欄を表示した後にコードを空のまま送信すると、送信せずエラーを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        TWO_FACTOR_REQUIRED_RESPONSE,
      )
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(200, { email: EMAIL, twoFactorEnabled: true }),
      )
      submit('Password1!')
      await screen.findByText(TWO_FACTOR_ENABLED_NOTICE)
      fireEvent.click(screen.getByRole('button', { name: '連携してログイン' }))
      expect(
        await screen.findByText('コードを入力してください'),
      ).toBeInTheDocument()
      expect(completeSSOLink).toHaveBeenCalledTimes(1)
    })

    it('案内は、言語を切り替えても切り替え後の言語で表示し続ける', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        TWO_FACTOR_REQUIRED_RESPONSE,
      )
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(200, { email: EMAIL, twoFactorEnabled: true }),
      )
      submit('Password1!')
      await screen.findByText(TWO_FACTOR_ENABLED_NOTICE)
      await act(async () => {
        await i18n.changeLanguage('en')
      })
      expect(
        await screen.findByText(
          'Two-factor authentication has been turned on. Please also enter the code from your authenticator app.',
        ),
      ).toBeInTheDocument()
    })

    it('取得し直した連携待ちが無効（410）なら、期限切れの表示をする', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        TWO_FACTOR_REQUIRED_RESPONSE,
      )
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(410, { code: 'GONE', message: 'x' }),
      )
      submit('Password1!')
      expect(await screen.findByText(EXPIRED_MESSAGE)).toBeInTheDocument()
      expectBackToLoginLink()
    })

    it('取得し直した連携先の2要素認証が無効なら、エラーを表示せず、パスワードだけで送信し直せる', async () => {
      const { onLinked } = await renderReadyPage()
      vi.mocked(completeSSOLink)
        .mockResolvedValueOnce(TWO_FACTOR_REQUIRED_RESPONSE)
        .mockResolvedValueOnce(response(200, user))
      vi.mocked(getCurrentSSOLink).mockResolvedValueOnce(
        response(200, { email: EMAIL, twoFactorEnabled: false }),
      )
      submit('Password1!')
      await waitFor(() => expect(getCurrentSSOLink).toHaveBeenCalledTimes(2))
      await waitFor(() =>
        expect(
          screen.getByRole('button', { name: '連携してログイン' }),
        ).toBeEnabled(),
      )
      expect(screen.queryByText(NETWORK_MESSAGE)).not.toBeInTheDocument()
      expect(
        screen.queryByText(TWO_FACTOR_ENABLED_NOTICE),
      ).not.toBeInTheDocument()
      expect(screen.queryByLabelText('認証コード')).not.toBeInTheDocument()
      expect(passwordInput().value).toBe('Password1!')
      fireEvent.click(screen.getByRole('button', { name: '連携してログイン' }))
      await waitFor(() => expect(onLinked).toHaveBeenCalledTimes(1))
      expect(completeSSOLink).toHaveBeenLastCalledWith({
        password: 'Password1!',
      })
    })

    it('取得し直しに失敗したら、入力を保持して通信失敗のエラーを表示する', async () => {
      await renderReadyPage()
      vi.mocked(completeSSOLink).mockResolvedValueOnce(
        TWO_FACTOR_REQUIRED_RESPONSE,
      )
      vi.mocked(getCurrentSSOLink).mockRejectedValueOnce(new TypeError('x'))
      submit('Password1!')
      expect(await screen.findByText(NETWORK_MESSAGE)).toBeInTheDocument()
      expect(passwordInput().value).toBe('Password1!')
    })
  })

  describe('キャンセル', () => {
    it('連携待ちを削除して onCancelled を呼ぶ', async () => {
      const { onCancelled } = await renderReadyPage()
      vi.mocked(cancelSSOLink).mockResolvedValueOnce(response(204))
      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      await waitFor(() => expect(onCancelled).toHaveBeenCalledTimes(1))
      expect(cancelSSOLink).toHaveBeenCalledTimes(1)
    })

    it('削除が500・通信失敗でも onCancelled を呼ぶ', async () => {
      const { onCancelled } = await renderReadyPage()
      vi.mocked(cancelSSOLink).mockRejectedValueOnce(new TypeError('x'))
      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      await waitFor(() => expect(onCancelled).toHaveBeenCalledTimes(1))
    })
  })
})
