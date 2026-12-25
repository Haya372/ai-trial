import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { withdrawAccount } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import WithdrawalDialog from './WithdrawalDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, withdrawAccount: vi.fn() }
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
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
    onWithdrawn: vi.fn(),
  }
  render(<WithdrawalDialog {...props} />, { wrapper })
  return props
}

function submitButton() {
  return screen.getByRole('button', { name: '退会する' })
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

describe('WithdrawalDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・説明文・「退会する」（destructive）・「キャンセル」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: '退会しますか？' }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        '退会すると、予定・タグ・共有リンク・空き時間のリンクがすべて削除され、元に戻せません。あなたが共有した予定を自分のカレンダーに追加している人のカレンダーからも、その予定が消えます。',
      ),
    ).toBeInTheDocument()
    // 破壊的な操作の色（Button の destructive variant）
    expect(submitButton()).toHaveClass('text-destructive')
    expect(cancelButton()).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(cancelButton())
    expect(onClose).toHaveBeenCalled()
  })

  it('204のとき、clearUserしてトーストを表示してonWithdrawnを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(response(204))
    const { onWithdrawn } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onWithdrawn).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
    expect(mockToastSuccess).toHaveBeenCalledWith('退会しました')
  })

  it('500のとき、エラー文言を表示する', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    const { onWithdrawn } = renderDialog()
    fireEvent.click(submitButton())
    expect(
      await screen.findByText('退会できませんでした。もう一度お試しください。'),
    ).toBeInTheDocument()
    expect(onWithdrawn).not.toHaveBeenCalled()
  })

  it('通信失敗のとき、エラー文言を表示する', async () => {
    vi.mocked(withdrawAccount).mockRejectedValueOnce(new Error('network'))
    renderDialog()
    fireEvent.click(submitButton())
    expect(
      await screen.findByText('退会できませんでした。もう一度お試しください。'),
    ).toBeInTheDocument()
  })

  it('401のとき、onUnauthorizedを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
  })

  it('403 REAUTH_REQUIREDのとき、onReauthRequiredを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { onReauthRequired } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
  })

  it('送信中はEscapeで閉じない', async () => {
    const { promise } = deferred<never>()
    vi.mocked(withdrawAccount).mockReturnValueOnce(promise)
    const { onClose } = renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(withdrawAccount).toHaveBeenCalled())
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })

  it('送信中はキャンセルが無効になる', async () => {
    const { promise } = deferred<never>()
    vi.mocked(withdrawAccount).mockReturnValueOnce(promise)
    renderDialog()
    fireEvent.click(submitButton())
    await waitFor(() => expect(withdrawAccount).toHaveBeenCalled())
    expect(cancelButton()).toBeDisabled()
  })
})
