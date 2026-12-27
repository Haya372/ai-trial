import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AccountTwoFactorResponse } from '../../../api/generated'
import TwoFactorSection from './TwoFactorSection'

const DESCRIPTION =
  'ログイン時に、パスワードに加えて認証アプリに表示されるコードを入力します。'
const PASSWORD_REQUIRED =
  '2要素認証を使うには、先にパスワードを設定してください。'
const ENABLE_BUTTON = '2要素認証を有効にする'
const REISSUE_BUTTON = 'リカバリーコードを再発行'
const DISABLE_BUTTON = '2要素認証を無効にする'
const ENABLED: AccountTwoFactorResponse = {
  enabled: true,
  enabledAt: '2026-11-30T15:30:00Z',
  recoveryCodeRemaining: 10,
}

function renderSection(
  hasPassword: boolean,
  twoFactor: AccountTwoFactorResponse,
) {
  const onEnable = vi.fn()
  const onReissue = vi.fn()
  const onDisable = vi.fn()
  render(
    <TwoFactorSection
      hasPassword={hasPassword}
      twoFactor={twoFactor}
      onEnable={onEnable}
      onReissue={onReissue}
      onDisable={onDisable}
    />,
  )
  return {
    onEnable,
    onReissue,
    onDisable,
    section: within(screen.getByRole('region', { name: '2要素認証' })),
  }
}

beforeEach(() => {
  // UTCとは日付がずれるTZにしないと、UTCで表示する誤った実装でも通ってしまう
  vi.stubEnv('TZ', 'Asia/Tokyo')
})

afterEach(() => {
  vi.unstubAllEnvs()
})

describe('TwoFactorSection', () => {
  it('パスワードを持ち無効なら、説明と「2要素認証を有効にする」ボタンを表示する', () => {
    const { section } = renderSection(true, { enabled: false })

    expect(
      section.getByRole('heading', { level: 2, name: '2要素認証' }),
    ).toBeInTheDocument()
    expect(section.getByText(DESCRIPTION)).toBeInTheDocument()
    expect(
      section.getByRole('button', { name: ENABLE_BUTTON }),
    ).toBeInTheDocument()
    expect(section.queryByText(PASSWORD_REQUIRED)).not.toBeInTheDocument()
  })

  it('「2要素認証を有効にする」を押すと onEnable を呼ぶ', () => {
    const { section, onEnable } = renderSection(true, { enabled: false })
    fireEvent.click(section.getByRole('button', { name: ENABLE_BUTTON }))
    expect(onEnable).toHaveBeenCalledTimes(1)
  })

  it('パスワードを持たないなら、パスワードの設定を促す文言だけを表示する', () => {
    const { section } = renderSection(false, { enabled: false })

    expect(section.getByText(PASSWORD_REQUIRED)).toBeInTheDocument()
    expect(section.queryByText(DESCRIPTION)).not.toBeInTheDocument()
    expect(section.queryByRole('button')).not.toBeInTheDocument()
  })

  it('有効なら、ブラウザのタイムゾーンでの有効化日と未使用のリカバリーコードの個数を表示する', () => {
    const { section } = renderSection(true, {
      enabled: true,
      enabledAt: '2026-11-30T15:30:00Z',
      recoveryCodeRemaining: 7,
    })

    expect(
      section.getByText('有効（2026年12月1日に有効化）'),
    ).toBeInTheDocument()
    expect(
      section.getByText('未使用のリカバリーコード: 7個'),
    ).toBeInTheDocument()
    expect(
      section.queryByRole('button', { name: ENABLE_BUTTON }),
    ).not.toBeInTheDocument()
    expect(section.queryByText(DESCRIPTION)).not.toBeInTheDocument()
  })

  it('有効なら、パスワードを持たない表示より有効の表示を優先する', () => {
    const { section } = renderSection(false, {
      enabled: true,
      enabledAt: '2026-11-30T15:30:00Z',
      recoveryCodeRemaining: 10,
    })

    expect(
      section.getByText('未使用のリカバリーコード: 10個'),
    ).toBeInTheDocument()
    expect(section.queryByText(PASSWORD_REQUIRED)).not.toBeInTheDocument()
  })

  it('有効なら、「リカバリーコードを再発行」と「2要素認証を無効にする」ボタンを表示する', () => {
    const { section } = renderSection(true, ENABLED)

    expect(
      section.getByRole('button', { name: REISSUE_BUTTON }),
    ).toBeInTheDocument()
    expect(
      section.getByRole('button', { name: DISABLE_BUTTON }),
    ).toBeInTheDocument()
  })

  it('無効なら、「リカバリーコードを再発行」と「2要素認証を無効にする」ボタンを表示しない', () => {
    const { section } = renderSection(true, { enabled: false })

    expect(
      section.queryByRole('button', { name: REISSUE_BUTTON }),
    ).not.toBeInTheDocument()
    expect(
      section.queryByRole('button', { name: DISABLE_BUTTON }),
    ).not.toBeInTheDocument()
  })

  it('「リカバリーコードを再発行」を押すと onReissue だけを呼ぶ', () => {
    const { section, onReissue, onDisable } = renderSection(true, ENABLED)
    fireEvent.click(section.getByRole('button', { name: REISSUE_BUTTON }))
    expect(onReissue).toHaveBeenCalledTimes(1)
    expect(onDisable).not.toHaveBeenCalled()
  })

  it('「2要素認証を無効にする」を押すと onDisable だけを呼ぶ', () => {
    const { section, onReissue, onDisable } = renderSection(true, ENABLED)
    fireEvent.click(section.getByRole('button', { name: DISABLE_BUTTON }))
    expect(onDisable).toHaveBeenCalledTimes(1)
    expect(onReissue).not.toHaveBeenCalled()
  })
})
