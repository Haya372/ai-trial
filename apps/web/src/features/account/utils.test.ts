import i18next from 'i18next'
import { describe, expect, it } from 'vitest'
import { linkedDateParts, providerLabel } from './utils'

const t = i18next.getFixedT('ja', 'account')

describe('linkedDateParts', () => {
  it('UTCの日時をブラウザのタイムゾーンの年月日にする', () => {
    // テスト環境のTZは固定されていないため、入力をローカル時刻から組み立てて期待する年月日をTZに左右されないようにする
    const linkedAt = new Date(2026, 11, 1, 0, 30).toISOString()

    expect(linkedDateParts(linkedAt)).toEqual({ year: 2026, month: 12, day: 1 })
  })
})

describe('providerLabel', () => {
  it('mock は「mock IdP」にする', () => {
    expect(providerLabel('mock', t)).toBe('mock IdP')
  })

  it('未知のIdP識別子はそのまま返す', () => {
    expect(providerLabel('unknown-idp', t)).toBe('unknown-idp')
  })
})
