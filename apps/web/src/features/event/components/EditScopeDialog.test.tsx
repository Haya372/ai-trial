import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import EditScopeDialog from './EditScopeDialog'

function renderDialog(
  props: Partial<React.ComponentProps<typeof EditScopeDialog>> = {},
) {
  const onOpenChange = vi.fn()
  const onSelect = vi.fn()
  render(
    <EditScopeDialog
      open={true}
      onOpenChange={onOpenChange}
      availability={{ scopes: ['single', 'future', 'all'], dateChanged: false }}
      onSelect={onSelect}
      pendingScope={null}
      errorMessage={null}
      {...props}
    />,
  )
  return { onOpenChange, onSelect }
}

describe('EditScopeDialog', () => {
  it('open が false のとき何も表示しない', () => {
    renderDialog({ open: false })
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('タイトル・説明と4つの選択肢を表示する', () => {
    renderDialog()
    expect(screen.getByText('繰り返し予定の変更')).toBeInTheDocument()
    expect(
      screen.getByText('変更する範囲を選んでください。'),
    ).toBeInTheDocument()
    for (const name of [
      'この予定のみ変更',
      '以降すべて変更',
      'すべて変更',
      'キャンセル',
    ]) {
      expect(screen.getByRole('button', { name })).toBeEnabled()
    }
  })

  it.each([
    ['この予定のみ変更', 'single'],
    ['以降すべて変更', 'future'],
    ['すべて変更', 'all'],
  ] as const)('「%s」を押すと onSelect を %s で呼ぶ', (name, scope) => {
    const { onSelect } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name }))
    expect(onSelect).toHaveBeenCalledWith(scope)
  })

  it('選べない範囲のボタンは無効にする', () => {
    renderDialog({
      availability: { scopes: ['future', 'all'], dateChanged: false },
    })
    expect(
      screen.getByRole('button', { name: 'この予定のみ変更' }),
    ).toBeDisabled()
    expect(screen.getByRole('button', { name: '以降すべて変更' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'すべて変更' })).toBeEnabled()
  })

  it('開始日が変わる場合は注記を表示する', () => {
    renderDialog({ availability: { scopes: ['single'], dateChanged: true } })
    expect(
      screen.getByText('繰り返しの日付が変わるため、この予定のみ変更できます'),
    ).toBeInTheDocument()
  })

  it('開始日が変わらない場合は注記を表示しない', () => {
    renderDialog()
    expect(
      screen.queryByText(
        '繰り返しの日付が変わるため、この予定のみ変更できます',
      ),
    ).not.toBeInTheDocument()
  })

  it('「キャンセル」を押すと onOpenChange(false) を呼ぶ', () => {
    const { onOpenChange, onSelect } = renderDialog()
    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('errorMessage があるときダイアログ内にアラートとして表示する', () => {
    renderDialog({ errorMessage: '予定の更新に失敗しました' })
    expect(screen.getByRole('alert')).toHaveTextContent(
      '予定の更新に失敗しました',
    )
  })

  it('errorMessage が null のときアラートを表示しない', () => {
    renderDialog()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('送信中は押したボタンをローディングにし、すべてのボタンを無効にする', () => {
    renderDialog({ pendingScope: 'all' })
    expect(screen.getByRole('button', { name: 'すべて変更' })).toHaveAttribute(
      'aria-busy',
      'true',
    )
    for (const name of ['この予定のみ変更', '以降すべて変更', 'キャンセル']) {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    }
  })

  it('送信中は Escape で閉じない', () => {
    const { onOpenChange } = renderDialog({ pendingScope: 'single' })
    fireEvent.keyDown(screen.getByRole('alertdialog'), { key: 'Escape' })
    expect(onOpenChange).not.toHaveBeenCalled()
  })
})
