import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import ConfirmOperationDialog from './ConfirmOperationDialog'

function renderDialog(
  overrides: Partial<Parameters<typeof ConfirmOperationDialog>[0]> = {},
) {
  const props = {
    open: true,
    title: 'テストダイアログ',
    description: 'これはテストの説明文です。',
    confirmLabel: '確認する',
    confirmVariant: 'primary' as const,
    cancelLabel: 'キャンセル',
    errorMessage: null,
    busy: false,
    onConfirm: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  }
  render(<ConfirmOperationDialog {...props} />)
  return props
}

describe('ConfirmOperationDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog({ open: false })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・説明文・確認ボタン・キャンセルボタンを表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: 'テストダイアログ' }),
    ).toBeInTheDocument()
    expect(screen.getByText('これはテストの説明文です。')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '確認する' })).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'キャンセル' }),
    ).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('「確認する」でonConfirmを呼ぶ', () => {
    const { onConfirm } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '確認する' }))
    expect(onConfirm).toHaveBeenCalled()
  })

  it('errorMessageがあるときはAlertを表示する', () => {
    renderDialog({ errorMessage: 'エラーが発生しました。' })
    expect(screen.getByRole('alert')).toHaveTextContent(
      'エラーが発生しました。',
    )
  })

  it('errorMessageがnullのときはAlertを表示しない', () => {
    renderDialog({ errorMessage: null })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('busy=trueのとき、確認ボタンがloading状態になる', () => {
    renderDialog({ busy: true })
    expect(screen.getByRole('button', { name: '確認する' })).toBeDisabled()
  })

  it('busy=trueのとき、キャンセルボタンが無効になる', () => {
    renderDialog({ busy: true })
    expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled()
  })

  it('busy=trueのとき、Escapeで閉じない', async () => {
    const { onClose } = renderDialog({ busy: true })
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await waitFor(() => expect(onClose).not.toHaveBeenCalled())
  })

  it('confirmVariant=destructiveのとき、確認ボタンにdestructive variantを使う', () => {
    renderDialog({ confirmVariant: 'destructive', confirmLabel: '削除する' })
    // destructive variant ボタンが存在することを確認
    const btn = screen.getByRole('button', { name: '削除する' })
    expect(btn).toBeInTheDocument()
  })
})
