import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import RecoveryCodesContent from './RecoveryCodesContent'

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

const CODES = Array.from({ length: 10 }, (_, i) => `abcd${i}-efgh${i}`)

function stubClipboard(writeText: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: vi.fn(writeText) },
    configurable: true,
  })
  return navigator.clipboard.writeText
}

function renderContent() {
  const onClose = vi.fn()
  render(<RecoveryCodesContent recoveryCodes={CODES} onClose={onClose} />)
  return { onClose }
}

afterEach(() => {
  vi.clearAllMocks()
  Object.defineProperty(navigator, 'clipboard', {
    value: undefined,
    configurable: true,
  })
})

describe('RecoveryCodesContent', () => {
  it('説明と10個のリカバリーコードを表示する', () => {
    renderContent()

    expect(
      screen.getByText(
        '認証アプリを使えなくなったときに、コードの代わりにログインで入力します。各コードは1回だけ使えます。このコードはこの画面を閉じると二度と表示されません。',
      ),
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem').map((el) => el.textContent)).toEqual(
      CODES,
    )
  })

  it('「コピー」で10個のコードを改行区切りでコピーし、「コピーしました」のトーストを表示する', async () => {
    const writeText = stubClipboard(() => Promise.resolve())
    renderContent()

    fireEvent.click(screen.getByRole('button', { name: 'コピー' }))

    await waitFor(() =>
      expect(mockToastSuccess).toHaveBeenCalledWith('コピーしました'),
    )
    expect(writeText).toHaveBeenCalledWith(CODES.join('\n'))
    expect(mockToastError).not.toHaveBeenCalled()
  })

  it('クリップボードへの書き込みに失敗したら、失敗のトーストを表示する', async () => {
    stubClipboard(() => Promise.reject(new Error('denied')))
    renderContent()

    fireEvent.click(screen.getByRole('button', { name: 'コピー' }))

    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(
        'コピーできませんでした。コードを選択してコピーしてください。',
      ),
    )
    expect(mockToastSuccess).not.toHaveBeenCalled()
  })

  it('クリップボードのAPIがない場合も、失敗のトーストを表示する', async () => {
    renderContent()

    fireEvent.click(screen.getByRole('button', { name: 'コピー' }))

    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(
        'コピーできませんでした。コードを選択してコピーしてください。',
      ),
    )
  })

  it('「閉じる」で onClose を呼ぶ', () => {
    const { onClose } = renderContent()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
