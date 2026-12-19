import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import PasswordRequiredDialog from './PasswordRequiredDialog'

function renderDialog(open = true) {
  const props = {
    open,
    onClose: vi.fn(),
    onSetupPassword: vi.fn(),
  }
  render(<PasswordRequiredDialog {...props} />)
  return props
}

describe('PasswordRequiredDialog', () => {
  it('閉じているときは何も表示しない', () => {
    renderDialog(false)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('見出し・説明文・「パスワードを設定」・「キャンセル」を表示する', () => {
    renderDialog()
    expect(
      screen.getByRole('heading', { name: '先にパスワードを設定してください' }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'パスワードが設定されていないため、IdP連携を解除するとログインできなくなります。パスワードを設定してから解除してください。',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'パスワードを設定' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'キャンセル' }),
    ).toBeInTheDocument()
  })

  it('「パスワードを設定」でonSetupPasswordを呼ぶ', () => {
    const { onSetupPassword } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'パスワードを設定' }))
    expect(onSetupPassword).toHaveBeenCalled()
  })

  it('「キャンセル」でonCloseを呼ぶ', () => {
    const { onClose } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onClose).toHaveBeenCalled()
  })
})
