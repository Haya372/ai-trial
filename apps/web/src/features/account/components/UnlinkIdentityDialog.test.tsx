import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { unlinkIdentity } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import UnlinkIdentityDialog from './UnlinkIdentityDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, unlinkIdentity: vi.fn() }
})

const { mockToastSuccess } = vi.hoisted(() => ({
  mockToastSuccess: vi.fn(),
}))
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

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={new QueryClient()}>
      {children}
    </QueryClientProvider>
  )
}

function renderDialog(open = true) {
  const props = {
    open,
    provider: 'mock',
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  render(<UnlinkIdentityDialog {...props} />, { wrapper })
  return props
}

function submitButton() {
  return screen.getByRole('button', { name: '解除する' })
}

function cancelButton() {
  return screen.getByRole('button', { name: 'キャンセル' })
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

describe('UnlinkIdentityDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・説明文・「解除する」・「キャンセル」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: 'IdP連携を解除しますか？' }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        '解除すると、「SSOでログイン」からこのIdPアカウントでログインできなくなります。メールアドレスとパスワードでのログインは引き続き使えます。',
      ),
    ).toBeInTheDocument()
    expect(submitButton()).toBeInTheDocument()
    expect(cancelButton()).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(cancelButton())
    expect(onClose).toHaveBeenCalled()
  })

  it('204のとき、トーストを表示してonCloseとonAccountStaleを呼ぶ', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(response(204))
    const { onClose, onAccountStale } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(mockToastSuccess).toHaveBeenCalledWith('IdP連携を解除しました')
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('通信失敗のとき、ボタンの上にエラーを表示してダイアログを開いたまま保つ', async () => {
    vi.mocked(unlinkIdentity).mockRejectedValueOnce(new Error('network'))
    const { onClose } = renderDialog()
    fireEvent.click(submitButton())
    expect(
      await screen.findByText('通信に失敗しました。もう一度お試しください。'),
    ).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('401のとき、onUnauthorizedを呼ぶ', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
  })

  it('403 REAUTH_REQUIREDのとき、onReauthRequiredを呼ぶ', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { onReauthRequired } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
  })

  it('409 PASSWORD_REQUIREDのとき、通信失敗の文言を表示する', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'PASSWORD_REQUIRED', message: '' }],
      }),
    )
    renderDialog()
    fireEvent.click(submitButton())
    expect(
      await screen.findByText('通信に失敗しました。もう一度お試しください。'),
    ).toBeInTheDocument()
  })

  it('送信中はEscapeで閉じない', async () => {
    const { promise } = deferred<never>()
    vi.mocked(unlinkIdentity).mockReturnValueOnce(promise)
    const { onClose } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(unlinkIdentity).toHaveBeenCalled())
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })

  it('送信中はキャンセルが無効になる', async () => {
    const { promise } = deferred<never>()
    vi.mocked(unlinkIdentity).mockReturnValueOnce(promise)
    renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(unlinkIdentity).toHaveBeenCalled())
    expect(cancelButton()).toBeDisabled()
  })
})
