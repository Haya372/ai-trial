import i18n from 'i18next'
import { describe, expect, it } from 'vitest'
import type { FreeBusyLinkSummary } from '../../api/generated'
import { formatFreeBusyLink, formatMinute } from './format'

function link(
  overrides: Partial<FreeBusyLinkSummary> = {},
): FreeBusyLinkSummary {
  return {
    id: '00000000-0000-4000-8000-000000000001',
    recipientNote: '田中さん',
    startDate: '2027-01-04',
    endDate: '2027-01-10',
    weekdays: [1, 2, 3, 4, 5],
    startMinute: 540,
    endMinute: 1080,
    timezone: 'Asia/Tokyo',
    expiresAt: '2027-01-10T15:00:00Z',
    createdAt: '2026-12-25T01:30:00Z',
    ...overrides,
  }
}

const t = i18n.getFixedT('ja', 'freebusy')

describe('formatMinute', () => {
  it.each([
    [0, '0:00'],
    [540, '9:00'],
    [570, '9:30'],
    [1440, '24:00'],
  ])('%i 分を %s にする', (minute, expected) => {
    expect(formatMinute(minute)).toBe(expected)
  })
})

describe('formatFreeBusyLink', () => {
  it('期間・曜日・時間帯を保存した値のまま書式化する', () => {
    const formatted = formatFreeBusyLink(
      link({ startDate: '2027-01-01', endDate: '2027-02-28' }),
      'America/Los_Angeles',
      t,
    )

    expect(formatted.period).toBe('2027年1月1日〜2027年2月28日')
    expect(formatted.weekdays).toBe('月・火・水・木・金')
    expect(formatted.timeWindow).toBe('9:00〜18:00')
  })

  it('曜日を受け取った順に月〜日の文字にして「・」でつなぐ', () => {
    const formatted = formatFreeBusyLink(
      link({ weekdays: [1, 6, 7] }),
      'Asia/Tokyo',
      t,
    )

    expect(formatted.weekdays).toBe('月・土・日')
  })

  it('時間帯の終了が 1440 分なら 24:00 と表示する', () => {
    const formatted = formatFreeBusyLink(
      link({ startMinute: 0, endMinute: 1440 }),
      'Asia/Tokyo',
      t,
    )

    expect(formatted.timeWindow).toBe('0:00〜24:00')
  })

  it('宛先メモを表示し、空なら「宛先メモなし」にする', () => {
    expect(formatFreeBusyLink(link(), 'Asia/Tokyo', t).recipientNote).toBe(
      '田中さん',
    )
    expect(
      formatFreeBusyLink(link({ recipientNote: '' }), 'Asia/Tokyo', t)
        .recipientNote,
    ).toBe('宛先メモなし')
  })

  it('有効期限・発行日時をリンクのタイムゾーンで書式化する', () => {
    const formatted = formatFreeBusyLink(link(), 'UTC', t)

    expect(formatted.expiresAt).toBe('2027年1月11日 0:00まで')
    expect(formatted.createdAt).toBe('2026年12月25日 10:30に発行')
    expect(formatted.timeZoneUnsupported).toBe(false)
  })

  it('リンクと端末のタイムゾーンが同じならタイムゾーン名を添えない', () => {
    expect(formatFreeBusyLink(link(), 'Asia/Tokyo', t).timeZoneLabel).toBeNull()
  })

  it('リンクと端末のタイムゾーンが異なればタイムゾーン名を添える', () => {
    expect(formatFreeBusyLink(link(), 'UTC', t).timeZoneLabel).toBe(
      '（Asia/Tokyo）',
    )
  })

  it('端末のタイムゾーンが分からなければタイムゾーン名を添える', () => {
    expect(formatFreeBusyLink(link(), undefined, t).timeZoneLabel).toBe(
      '（Asia/Tokyo）',
    )
  })

  it('ブラウザが解釈できないタイムゾーン名なら、有効期限・発行日時を端末のタイムゾーンで書式化する', () => {
    const formatted = formatFreeBusyLink(
      link({ timezone: 'Foo/Bar' }),
      'UTC',
      t,
    )

    expect(formatted.expiresAt).toBe('2027年1月10日 15:00まで')
    expect(formatted.createdAt).toBe('2026年12月25日 1:30に発行')
    expect(formatted.timeZoneUnsupported).toBe(true)
    expect(formatted.timeZoneLabel).toBe('（Foo/Bar）')
    expect(formatted.period).toBe('2027年1月4日〜2027年1月10日')
  })
})
