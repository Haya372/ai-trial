import i18next from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { linkedDateParts, providerLabel } from './utils'

const t = i18next.getFixedT('ja', 'account')

describe('linkedDateParts', () => {
  beforeEach(() => {
    // UTCとは日付がずれるTZにしないと、UTCで判定する誤った実装でも通ってしまう
    vi.stubEnv('TZ', 'Asia/Tokyo')
  })

  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('UTCの日時をブラウザのタイムゾーンの年月日にする', () => {
    expect(linkedDateParts('2026-11-30T15:30:00Z')).toEqual({
      year: 2026,
      month: 12,
      day: 1,
    })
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
