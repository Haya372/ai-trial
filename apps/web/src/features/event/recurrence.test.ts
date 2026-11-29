import i18next from 'i18next'
import { describe, expect, it } from 'vitest'
import type {
  RecurrenceEnd,
  RecurrencePattern,
  RecurringSeriesResponse,
} from '../../api/generated'
import {
  formatRecurrenceEnd,
  formatRecurrencePattern,
  formatRecurrenceSummary,
  isRecurringEvent,
  toZonedDateParts,
} from './recurrence'

const t = i18next.getFixedT('ja', 'event')

function series(
  pattern: RecurrencePattern,
  end: RecurrenceEnd,
  timezone = 'Asia/Tokyo',
): RecurringSeriesResponse {
  return { id: 'series-1', pattern, end, timezone }
}

// 2026-12-07 (Mon) 10:00 in Asia/Tokyo = 2026-12-07T01:00:00Z
const MONDAY_10AM_TOKYO = '2026-12-07T01:00:00Z'

describe('isRecurringEvent', () => {
  const recurringSeries = series({ type: 'daily' }, { type: 'indefinite' })

  it('シリーズに属する自分の予定はtrue', () => {
    expect(isRecurringEvent({ recurringSeries, isSubscribed: false })).toBe(
      true,
    )
  })

  it('単発の予定はfalse', () => {
    expect(
      isRecurringEvent({ recurringSeries: null, isSubscribed: false }),
    ).toBe(false)
  })

  it('共有リンクから追加した予定はrecurringSeriesがあってもfalse', () => {
    expect(isRecurringEvent({ recurringSeries, isSubscribed: true })).toBe(
      false,
    )
  })
})

describe('toZonedDateParts', () => {
  it('UTCの日時を指定タイムゾーンのローカル日付・曜日に変換する', () => {
    // 2026-12-06 (Sun) 23:00 UTC = 2026-12-07 (Mon) 08:00 Asia/Tokyo
    expect(toZonedDateParts('2026-12-06T23:00:00Z', 'Asia/Tokyo')).toEqual({
      year: 2026,
      month: 12,
      day: 7,
      weekday: 1,
    })
  })

  it('UTCより遅れたタイムゾーンでは前日になる', () => {
    // 2026-12-07 (Mon) 01:00 UTC = 2026-12-06 (Sun) 17:00 America/Los_Angeles
    expect(
      toZonedDateParts('2026-12-07T01:00:00Z', 'America/Los_Angeles'),
    ).toEqual({ year: 2026, month: 12, day: 6, weekday: 0 })
  })

  it('解釈できないタイムゾーンでも例外を投げない', () => {
    expect(() =>
      toZonedDateParts(MONDAY_10AM_TOKYO, 'Invalid/Zone'),
    ).not.toThrow()
  })
})

describe('formatRecurrencePattern', () => {
  // 2026-12-14 is the 2nd Monday of December
  const secondMonday = { year: 2026, month: 12, day: 14, weekday: 1 }

  it.each<[RecurrencePattern, string]>([
    [{ type: 'daily' }, '毎日'],
    [{ type: 'weekly' }, '毎週 月曜日'],
    [{ type: 'biweekly' }, '隔週 月曜日'],
    [{ type: 'monthly_day' }, '毎月 14日'],
    [{ type: 'monthly_nth_weekday', monthlyNth: '2' }, '毎月 第2月曜日'],
    [{ type: 'monthly_nth_weekday', monthlyNth: 'last' }, '毎月 最終月曜日'],
  ])('%j → %s', (pattern, expected) => {
    expect(formatRecurrencePattern(t, pattern, secondMonday)).toBe(expected)
  })

  it('第N曜日のNは日付から導出せずmonthlyNthを使う', () => {
    // 2026-12-28 is both the 4th and the last Monday
    const fourthMonday = { year: 2026, month: 12, day: 28, weekday: 1 }
    expect(
      formatRecurrencePattern(
        t,
        { type: 'monthly_nth_weekday', monthlyNth: '4' },
        fourthMonday,
      ),
    ).toBe('毎月 第4月曜日')
  })
})

describe('formatRecurrenceEnd', () => {
  it('無期限', () => {
    expect(formatRecurrenceEnd(t, { type: 'indefinite' })).toBe('無期限')
  })

  it('終了日はタイムゾーン変換せず月日をゼロ埋めして表示する', () => {
    expect(
      formatRecurrenceEnd(t, { type: 'until_date', untilDate: '2027-03-01' }),
    ).toBe('2027/03/01まで')
  })

  it('回数', () => {
    expect(formatRecurrenceEnd(t, { type: 'count', count: 10 })).toBe('10回')
  })

  it('引き継いだ残り回数の1回もそのまま表示する', () => {
    expect(formatRecurrenceEnd(t, { type: 'count', count: 1 })).toBe('1回')
  })

  it('契約外で値が欠けている場合は空文字を返す', () => {
    expect(formatRecurrenceEnd(t, { type: 'until_date' })).toBe('')
    expect(formatRecurrenceEnd(t, { type: 'count' })).toBe('')
  })
})

describe('formatRecurrenceSummary', () => {
  it('パターンと終了条件を「・」でつなぐ', () => {
    expect(
      formatRecurrenceSummary(
        t,
        series({ type: 'weekly' }, { type: 'count', count: 10 }),
        MONDAY_10AM_TOKYO,
      ),
    ).toBe('毎週 月曜日・10回')
  })

  it('曜日はシリーズのタイムゾーンで求める', () => {
    // Thursday 2026-12-10 08:00 in Asia/Tokyo is Wednesday in UTC
    expect(
      formatRecurrenceSummary(
        t,
        series(
          { type: 'biweekly' },
          { type: 'until_date', untilDate: '2027-03-31' },
        ),
        '2026-12-09T23:00:00Z',
      ),
    ).toBe('隔週 木曜日・2027/03/31まで')
  })

  it('無期限も明示する', () => {
    expect(
      formatRecurrenceSummary(
        t,
        series({ type: 'daily' }, { type: 'indefinite' }),
        MONDAY_10AM_TOKYO,
      ),
    ).toBe('毎日・無期限')
  })

  it('終了条件が欠けている場合はパターンだけを返す', () => {
    expect(
      formatRecurrenceSummary(
        t,
        series({ type: 'daily' }, { type: 'count' }),
        MONDAY_10AM_TOKYO,
      ),
    ).toBe('毎日')
  })

  it('英語では「, 」でつなぎ回数を複数形にする', () => {
    const en = i18next.getFixedT('en', 'event')
    expect(
      formatRecurrenceSummary(
        en,
        series({ type: 'weekly' }, { type: 'count', count: 10 }),
        MONDAY_10AM_TOKYO,
      ),
    ).toBe('Weekly on Monday, 10 times')
    expect(
      formatRecurrenceSummary(
        en,
        series(
          { type: 'monthly_nth_weekday', monthlyNth: '2' },
          { type: 'until_date', untilDate: '2027-03-31' },
        ),
        '2026-12-14T01:00:00Z',
      ),
    ).toBe('Monthly on the 2nd Monday, Until 3/31/2027')
  })
})
