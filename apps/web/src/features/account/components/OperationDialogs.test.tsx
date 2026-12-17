import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { setupPassword } from '../../../api/generated'
import type { ReauthOperation } from '../reauth'
import OperationDialogs from './OperationDialogs'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, setupPassword: vi.fn() }
})

function renderDialogs(operation: ReauthOperation | null) {
  const props = {
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  render(<OperationDialogs operation={operation} {...props} />)
  return props
}

afterEach(() => {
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
})
