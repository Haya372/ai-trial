import i18next from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { formatTotpSecret, localDateParts, providerLabel } from './utils'

const t = i18next.getFixedT('ja', 'account')

describe('localDateParts', () => {
  beforeEach(() => {
    // UTCとは日付がずれるTZにしないと、UTCで判定する誤った実装でも通ってしまう
    vi.stubEnv('TZ', 'Asia/Tokyo')
  })

  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('UTCの日時をブラウザのタイムゾーンの年月日にする', () => {
    expect(localDateParts('2026-11-30T15:30:00Z')).toEqual({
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

describe('formatTotpSecret', () => {
  it('4文字ごとに半角スペースで区切る', () => {
    expect(formatTotpSecret('JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP')).toBe(
      'JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP',
    )
  })

  it('4文字で割り切れない場合は最後の区切りを短くする', () => {
    expect(formatTotpSecret('ABCDEF')).toBe('ABCD EF')
  })
})
