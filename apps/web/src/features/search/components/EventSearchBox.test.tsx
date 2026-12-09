import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import EventSearchBox from './EventSearchBox'

function setup() {
  const onSearch = vi.fn()
  render(<EventSearchBox onSearch={onSearch} />)
  const input = screen.getByRole('textbox', { name: '予定を検索' })
  const button = screen.getByRole('button', { name: '検索' })
  return { onSearch, input, button }
}

describe('EventSearchBox', () => {
  it('プレースホルダー「予定を検索」の検索欄を表示する', () => {
    const { input } = setup()

    expect(input).toHaveAttribute('placeholder', '予定を検索')
  })

  it('検索欄の入力を100文字までに制限する', () => {
    const { input } = setup()

    expect(input).toHaveAttribute('maxLength', '100')
  })

  it('未入力のときは「検索」ボタンを無効にする', () => {
    const { button } = setup()

    expect(button).toBeDisabled()
  })

  it('空白だけのときは「検索」ボタンを無効にし、Enterでも検索しない', () => {
    const { onSearch, input, button } = setup()

    fireEvent.change(input, { target: { value: '   ' } })
    fireEvent.submit(input)

    expect(button).toBeDisabled()
    expect(onSearch).not.toHaveBeenCalled()
  })

  it('「検索」ボタンのクリックで、前後の空白を除いたキーワードを通知し、入力欄の値は残す', () => {
    const { onSearch, input, button } = setup()

    fireEvent.change(input, { target: { value: '  定例 MTG  ' } })
    fireEvent.click(button)

    expect(onSearch).toHaveBeenCalledWith('定例 MTG')
    expect(input).toHaveValue('  定例 MTG  ')
  })

  it('Enterキー（フォーム送信）でも検索する', () => {
    const { onSearch, input } = setup()

    fireEvent.change(input, { target: { value: '定例' } })
    fireEvent.submit(input)

    expect(onSearch).toHaveBeenCalledWith('定例')
  })

  it('ちょうど100文字のキーワードで検索できる', () => {
    const { onSearch, input, button } = setup()
    const keyword = 'あ'.repeat(100)

    fireEvent.change(input, { target: { value: keyword } })
    fireEvent.click(button)

    expect(onSearch).toHaveBeenCalledWith(keyword)
  })
})
