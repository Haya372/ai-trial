import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import DeleteScopeDialog from './DeleteScopeDialog'

function renderDialog(
  props: Partial<React.ComponentProps<typeof DeleteScopeDialog>> = {},
) {
  const onOpenChange = vi.fn()
  const onSelect = vi.fn()
  render(
    <DeleteScopeDialog
      open={true}
      onOpenChange={onOpenChange}
      onSelect={onSelect}
      pendingScope={null}
      errorMessage={null}
      {...props}
    />,
  )
  return { onOpenChange, onSelect }
}

describe('DeleteScopeDialog', () => {
  it('open が false のとき何も表示しない', () => {
    renderDialog({ open: false })
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('タイトル・説明と4つの選択肢を表示する', () => {
    renderDialog()
    expect(screen.getByText('繰り返し予定の削除')).toBeInTheDocument()
    expect(
      screen.getByText(
        '削除する範囲を選んでください。この操作は取り消せません。',
      ),
    ).toBeInTheDocument()
    for (const name of [
      'この予定のみ削除',
      '以降すべて削除',
      'すべて削除',
      'キャンセル',
    ]) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
  })

  it.each([
    ['この予定のみ削除', 'single'],
    ['以降すべて削除', 'future'],
    ['すべて削除', 'all'],
  ] as const)('「%s」を押すと onSelect を %s で呼ぶ', (name, scope) => {
    const { onSelect } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name }))
    expect(onSelect).toHaveBeenCalledWith(scope)
  })

  it('「キャンセル」を押すと onOpenChange(false) を呼ぶ', () => {
    const { onOpenChange, onSelect } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('errorMessage があるときダイアログ内にアラートとして表示する', () => {
    renderDialog({ errorMessage: '予定の削除に失敗しました' })
    expect(screen.getByRole('alert')).toHaveTextContent(
      '予定の削除に失敗しました',
    )
  })

  it('errorMessage が null のときアラートを表示しない', () => {
    renderDialog()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('削除中は押したボタンをローディングにし、すべてのボタンを無効にする', () => {
    renderDialog({ pendingScope: 'future' })
    expect(
      screen.getByRole('button', { name: '以降すべて削除' }),
    ).toHaveAttribute('aria-busy', 'true')
    for (const name of ['この予定のみ削除', 'すべて削除', 'キャンセル']) {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    }
  })

  it('削除中は Escape で閉じない', () => {
    const { onOpenChange } = renderDialog({ pendingScope: 'single' })
    fireEvent.keyDown(screen.getByRole('alertdialog'), { key: 'Escape' })
    expect(onOpenChange).not.toHaveBeenCalled()
  })
})
