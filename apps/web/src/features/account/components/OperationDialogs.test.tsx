import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  requestEmailChange,
  setupPassword,
  startTwoFactorRegistration,
  unlinkIdentity,
  withdrawAccount,
} from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import type { ReauthOperation } from '../reauth'
import OperationDialogs from './OperationDialogs'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    setupPassword: vi.fn(),
    requestEmailChange: vi.fn(),
    unlinkIdentity: vi.fn(),
    withdrawAccount: vi.fn(),
    startTwoFactorRegistration: vi.fn(),
  }
})

function wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={new QueryClient()}>
      {children}
    </QueryClientProvider>
  )
}

function renderDialogs(
  operation: ReauthOperation | null,
  unlinkProvider: string | null = null,
) {
  const props = {
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
    onWithdrawn: vi.fn(),
    unlinkProvider,
  }
  render(<OperationDialogs operation={operation} {...props} />, { wrapper })
  return props
}

afterEach(() => {
  useAuthStore.setState({ user: null })
  vi.clearAllMocks()
})

describe('OperationDialogs', () => {
  it('操作がpasswordSetupなら「パスワードを設定」ダイアログを開く', () => {
    renderDialogs('passwordSetup')
    expect(
      screen.getByRole('heading', { name: 'パスワードを設定' }),
    ).toBeInTheDocument()
  })

  it.each([null, 'emailChange'] as const)(
    '操作が%sなら「パスワードを設定」ダイアログを開かない',
    (operation) => {
      renderDialogs(operation)
      expect(
        screen.queryByRole('heading', { name: 'パスワードを設定' }),
      ).not.toBeInTheDocument()
    },
  )

  it('「パスワードを設定」ダイアログでREAUTH_REQUIREDを受けたら、操作passwordSetupを渡す', async () => {
    vi.mocked(setupPassword).mockResolvedValueOnce({
      status: 403,
      data: { code: 'REAUTH_REQUIRED', message: '' },
      headers: new Headers(),
    } as never)
    const { onReauthRequired } = renderDialogs('passwordSetup')
    fireEvent.change(screen.getByLabelText('新しいパスワード'), {
      target: { value: 'NewPass1!' },
    })
    fireEvent.click(screen.getByRole('button', { name: '設定する' }))
    await waitFor(() =>
      expect(onReauthRequired).toHaveBeenCalledWith('passwordSetup'),
    )
  })

  it('「パスワードを設定」ダイアログの「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialogs('passwordSetup')
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('操作がemailChangeなら「メールアドレスを変更」ダイアログを開く', () => {
    renderDialogs('emailChange')
    expect(
      screen.getByRole('heading', { name: 'メールアドレスを変更' }),
    ).toBeInTheDocument()
  })

  it.each([null, 'passwordSetup'] as const)(
    '操作が%sなら「メールアドレスを変更」ダイアログを開かない',
    (operation) => {
      renderDialogs(operation)
      expect(
        screen.queryByRole('heading', { name: 'メールアドレスを変更' }),
      ).not.toBeInTheDocument()
    },
  )

  it('「メールアドレスを変更」ダイアログでREAUTH_REQUIREDを受けたら、操作emailChangeを渡す', async () => {
    vi.mocked(requestEmailChange).mockResolvedValueOnce({
      status: 403,
      data: { code: 'REAUTH_REQUIRED', message: '' },
      headers: new Headers(),
    } as never)
    const { onReauthRequired } = renderDialogs('emailChange')
    fireEvent.change(screen.getByLabelText('新しいメールアドレス'), {
      target: { value: 'new@example.com' },
    })
    fireEvent.click(screen.getByRole('button', { name: '確認メールを送信' }))
    await waitFor(() =>
      expect(onReauthRequired).toHaveBeenCalledWith('emailChange'),
    )
  })

  it('操作がunlinkIdentityでunlinkProviderがある場合、「IdP連携を解除しますか？」ダイアログを開く', () => {
    renderDialogs('unlinkIdentity', 'mock')
    expect(
      screen.getByRole('heading', { name: 'IdP連携を解除しますか？' }),
    ).toBeInTheDocument()
  })

  it('操作がunlinkIdentityでunlinkProviderがnullなら、解除ダイアログを開かない', () => {
    renderDialogs('unlinkIdentity', null)
    expect(
      screen.queryByRole('heading', { name: 'IdP連携を解除しますか？' }),
    ).not.toBeInTheDocument()
  })

  it.each([null, 'emailChange'] as const)(
    '操作が%sなら解除ダイアログを開かない',
    (operation) => {
      renderDialogs(operation, 'mock')
      expect(
        screen.queryByRole('heading', { name: 'IdP連携を解除しますか？' }),
      ).not.toBeInTheDocument()
    },
  )

  it('解除ダイアログでREAUTH_REQUIREDを受けたら、操作unlinkIdentityを渡す', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce({
      status: 403,
      data: { code: 'REAUTH_REQUIRED', message: '' },
      headers: new Headers(),
    } as never)
    const { onReauthRequired } = renderDialogs('unlinkIdentity', 'mock')
    fireEvent.click(screen.getByRole('button', { name: '解除する' }))
    await waitFor(() =>
      expect(onReauthRequired).toHaveBeenCalledWith('unlinkIdentity'),
    )
  })

  it('操作がwithdrawalなら「退会しますか？」ダイアログを開く', () => {
    renderDialogs('withdrawal')
    expect(
      screen.getByRole('heading', { name: '退会しますか？' }),
    ).toBeInTheDocument()
  })

  it.each([null, 'emailChange'] as const)(
    '操作が%sなら退会ダイアログを開かない',
    (operation) => {
      renderDialogs(operation)
      expect(
        screen.queryByRole('heading', { name: '退会しますか？' }),
      ).not.toBeInTheDocument()
    },
  )

  it('退会ダイアログでREAUTH_REQUIREDを受けたら、操作withdrawalを渡す', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce({
      status: 403,
      data: { code: 'REAUTH_REQUIRED', message: '' },
      headers: new Headers(),
    } as never)
    const { onReauthRequired } = renderDialogs('withdrawal')
    fireEvent.click(screen.getByRole('button', { name: '退会する' }))
    await waitFor(() =>
      expect(onReauthRequired).toHaveBeenCalledWith('withdrawal'),
    )
  })

  it('退会ダイアログの「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialogs('withdrawal')
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('操作がtwoFactorEnableなら「2要素認証を有効にする」ダイアログを開く', () => {
    vi.mocked(startTwoFactorRegistration).mockReturnValueOnce(
      new Promise(() => {}),
    )
    renderDialogs('twoFactorEnable')
    expect(
      screen.getByRole('heading', { name: '2要素認証を有効にする' }),
    ).toBeInTheDocument()
  })

  it('操作がtwoFactorEnable以外なら「2要素認証を有効にする」ダイアログを開かない', () => {
    renderDialogs('withdrawal')
    expect(
      screen.queryByRole('heading', { name: '2要素認証を有効にする' }),
    ).not.toBeInTheDocument()
    expect(startTwoFactorRegistration).not.toHaveBeenCalled()
  })

  it('2要素認証の有効化ダイアログでREAUTH_REQUIREDを受けたら、操作twoFactorEnableを渡す', async () => {
    vi.mocked(startTwoFactorRegistration).mockResolvedValueOnce({
      status: 403,
      data: { code: 'REAUTH_REQUIRED', message: '' },
      headers: new Headers(),
    } as never)
    const { onReauthRequired } = renderDialogs('twoFactorEnable')
    await waitFor(() =>
      expect(onReauthRequired).toHaveBeenCalledWith('twoFactorEnable'),
    )
  })
})
