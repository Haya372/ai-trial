import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import ConfirmOperationContent from './ConfirmOperationContent'

function renderContent(
  overrides: Partial<Parameters<typeof ConfirmOperationContent>[0]> = {},
) {
  const props = {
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
  render(<ConfirmOperationContent {...props} />)
  return props
}

describe('ConfirmOperationContent', () => {
  it('説明文・確認ボタン・キャンセルボタンを表示する', () => {
    renderContent()
    expect(screen.getByText('これはテストの説明文です。')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '確認する' })).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'キャンセル' }),
    ).toBeInTheDocument()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderContent()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('「確認する」でonConfirmを呼ぶ', () => {
    const { onConfirm } = renderContent()
    fireEvent.click(screen.getByRole('button', { name: '確認する' }))
    expect(onConfirm).toHaveBeenCalled()
  })

  it('errorMessageがあるときはAlertを表示する', () => {
    renderContent({ errorMessage: 'エラーが発生しました。' })
    expect(screen.getByRole('alert')).toHaveTextContent(
      'エラーが発生しました。',
    )
  })

  it('errorMessageがnullのときはAlertを表示しない', () => {
    renderContent({ errorMessage: null })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('busy=trueのとき、確認ボタンとキャンセルボタンが無効になる', () => {
    renderContent({ busy: true })
    expect(screen.getByRole('button', { name: '確認する' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled()
  })
})
