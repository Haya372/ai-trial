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
  getEditScopeAvailability,
  getRepeatItems,
  getRepeatOptions,
  isRecurrenceChanged,
  isRecurringEvent,
  monthlyNthCandidates,
  type RecurrenceFormValues,
  repeatOptionLabel,
  spanLimitDate,
  toDateString,
  toRecurrenceFormValues,
  toRecurrenceSpec,
  toZonedDateParts,
  toZonedDateString,
  type ZonedDateParts,
} from './recurrence'
import { toDateTimeLocalValue } from './utils'

const t = i18next.getFixedT('ja', 'event')
const tEn = i18next.getFixedT('en', 'event')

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

function local(value: string): ZonedDateParts {
  const [year, month, day] = value.split('-').map(Number)
  return {
    year,
    month,
    day,
    weekday: new Date(Date.UTC(year, month - 1, day)).getUTCDay(),
  }
}

describe('monthlyNthCandidates', () => {
  it('第1週の日は第1だけを返す', () => {
    expect(monthlyNthCandidates(local('2026-09-01'))).toEqual(['1'])
  })

  it('第4週で最終週でない日は第4だけを返す', () => {
    expect(monthlyNthCandidates(local('2026-09-22'))).toEqual(['4'])
  })

  it('第4週かつ最終週の日は第4と最終を返す', () => {
    expect(monthlyNthCandidates(local('2026-09-24'))).toEqual(['4', 'last'])
  })

  it('第5週の日は最終だけを返す', () => {
    expect(monthlyNthCandidates(local('2026-09-29'))).toEqual(['last'])
  })
})

describe('getRepeatOptions', () => {
  it('開始日に当てはまる第N曜日の候補だけを画面の順で返す', () => {
    expect(getRepeatOptions(local('2026-09-24'))).toEqual([
      'none',
      'daily',
      'weekly',
      'biweekly',
      'monthly_day',
      'monthly_nth_4',
      'monthly_nth_last',
    ])
  })

  it('第5週の日は第N曜日として最終だけを返す', () => {
    expect(getRepeatOptions(local('2026-09-29'))).toEqual([
      'none',
      'daily',
      'weekly',
      'biweekly',
      'monthly_day',
      'monthly_nth_last',
    ])
  })
})

describe('repeatOptionLabel', () => {
  const start = local('2026-09-15')

  it.each([
    ['none', '繰り返さない'],
    ['daily', '毎日'],
    ['weekly', '毎週 火曜日'],
    ['biweekly', '隔週 火曜日'],
    ['monthly_day', '毎月 15日'],
    ['monthly_nth_3', '毎月 第3火曜日'],
    ['monthly_nth_last', '毎月 最終火曜日'],
  ] as const)('%s は「%s」になる', (option, expected) => {
    expect(repeatOptionLabel(option, start, t)).toBe(expected)
  })

  it('英語では語順を変えて表示する', () => {
    expect(repeatOptionLabel('weekly', start, tEn)).toBe('Weekly on Tuesday')
    expect(repeatOptionLabel('monthly_nth_3', start, tEn)).toBe(
      'Monthly on the 3rd Tuesday',
    )
  })
})

describe('spanLimitDate', () => {
  it('開始日の2年後の同月同日を返す', () => {
    expect(spanLimitDate('2026-09-15')).toBe('2028-09-15')
  })

  it('2年後に同じ日がない場合は月末を返す', () => {
    expect(spanLimitDate('2028-02-29')).toBe('2030-02-28')
  })
})

describe('toRecurrenceSpec', () => {
  const base: RecurrenceFormValues = {
    repeat: 'weekly',
    endType: 'indefinite',
    untilDate: '',
    count: '',
  }

  it('繰り返さないときは null を返す', () => {
    expect(toRecurrenceSpec({ ...base, repeat: 'none' }, 'Asia/Tokyo')).toBe(
      null,
    )
  })

  it('パターンと無期限をタイムゾーンつきで変換する', () => {
    expect(toRecurrenceSpec(base, 'Asia/Tokyo')).toEqual({
      pattern: { type: 'weekly' },
      end: { type: 'indefinite' },
      timezone: 'Asia/Tokyo',
    })
  })

  it('第N曜日は monthly_nth_weekday と monthlyNth に変換する', () => {
    expect(
      toRecurrenceSpec({ ...base, repeat: 'monthly_nth_last' }, 'Asia/Tokyo')
        ?.pattern,
    ).toEqual({ type: 'monthly_nth_weekday', monthlyNth: 'last' })
  })

  it('終了日を指定したときは untilDate を送る', () => {
    expect(
      toRecurrenceSpec(
        { ...base, endType: 'until_date', untilDate: '2027-03-31' },
        'Asia/Tokyo',
      )?.end,
    ).toEqual({ type: 'until_date', untilDate: '2027-03-31' })
  })

  it('回数を指定したときは数値の count を送る', () => {
    expect(
      toRecurrenceSpec({ ...base, endType: 'count', count: '10' }, 'Asia/Tokyo')
        ?.end,
    ).toEqual({ type: 'count', count: 10 })
  })
})

describe('toDateString', () => {
  it('ZonedDateParts を YYYY-MM-DD にする', () => {
    expect(toDateString(local('2026-09-05'))).toBe('2026-09-05')
  })
})

describe('toRecurrenceFormValues', () => {
  it.each<[RecurrencePattern, RecurrenceFormValues['repeat']]>([
    [{ type: 'daily' }, 'daily'],
    [{ type: 'weekly' }, 'weekly'],
    [{ type: 'biweekly' }, 'biweekly'],
    [{ type: 'monthly_day' }, 'monthly_day'],
    [{ type: 'monthly_nth_weekday', monthlyNth: '2' }, 'monthly_nth_2'],
    [{ type: 'monthly_nth_weekday', monthlyNth: 'last' }, 'monthly_nth_last'],
  ])('パターン %j は %s になる', (pattern, repeat) => {
    expect(
      toRecurrenceFormValues(series(pattern, { type: 'indefinite' })),
    ).toEqual({ repeat, endType: 'indefinite', untilDate: '', count: '' })
  })

  it('終了日はそのまま入れる', () => {
    expect(
      toRecurrenceFormValues(
        series(
          { type: 'weekly' },
          { type: 'until_date', untilDate: '2027-03-31' },
        ),
      ),
    ).toEqual({
      repeat: 'weekly',
      endType: 'until_date',
      untilDate: '2027-03-31',
      count: '',
    })
  })

  it('引き継いだ1回を含め回数を文字列にする', () => {
    expect(
      toRecurrenceFormValues(
        series({ type: 'weekly' }, { type: 'count', count: 1 }),
      ),
    ).toEqual({ repeat: 'weekly', endType: 'count', untilDate: '', count: '1' })
  })
})

describe('isRecurrenceChanged', () => {
  const initial: RecurrenceFormValues = {
    repeat: 'weekly',
    endType: 'count',
    untilDate: '',
    count: '10',
  }

  it('同じ設定なら false', () => {
    expect(isRecurrenceChanged({ ...initial }, initial)).toBe(false)
  })

  it('パターンを変えると true', () => {
    expect(isRecurrenceChanged({ ...initial, repeat: 'daily' }, initial)).toBe(
      true,
    )
  })

  it('終了条件の種類を変えると true', () => {
    expect(
      isRecurrenceChanged({ ...initial, endType: 'indefinite' }, initial),
    ).toBe(true)
  })

  it('回数を変えると true', () => {
    expect(isRecurrenceChanged({ ...initial, count: '5' }, initial)).toBe(true)
  })

  it('回数は数値で比べる', () => {
    expect(isRecurrenceChanged({ ...initial, count: '010' }, initial)).toBe(
      false,
    )
  })

  it('終了日を変えると true', () => {
    const untilInitial: RecurrenceFormValues = {
      ...initial,
      endType: 'until_date',
      untilDate: '2027-03-31',
      count: '',
    }
    expect(
      isRecurrenceChanged(
        { ...untilInitial, untilDate: '2027-04-30' },
        untilInitial,
      ),
    ).toBe(true)
  })

  it('使われていない欄の違いは比べない', () => {
    const indefinite: RecurrenceFormValues = {
      ...initial,
      endType: 'indefinite',
      count: '',
    }
    expect(
      isRecurrenceChanged(
        { ...indefinite, count: '3', untilDate: '2027-01-01' },
        indefinite,
      ),
    ).toBe(false)
  })

  it('どちらも繰り返さないなら終了条件の違いは比べない', () => {
    expect(
      isRecurrenceChanged(
        { ...initial, repeat: 'none', endType: 'indefinite' },
        { ...initial, repeat: 'none' },
      ),
    ).toBe(false)
  })
})

describe('getEditScopeAvailability', () => {
  const initial: RecurrenceFormValues = {
    repeat: 'weekly',
    endType: 'indefinite',
    untilDate: '',
    count: '',
  }
  // 2026-12-07 (Mon) 10:00 Asia/Tokyo
  const originalStartAt = MONDAY_10AM_TOKYO
  const timezone = 'Asia/Tokyo'
  const sameStart = toDateTimeLocalValue(originalStartAt)

  function availability(
    values: Partial<RecurrenceFormValues> & { startAt?: string },
  ) {
    return getEditScopeAvailability({
      values: { ...initial, startAt: sameStart, ...values },
      initial,
      originalStartAt,
      timezone,
    })
  }

  it('変更がなければ3つの範囲すべてを選べる', () => {
    expect(availability({})).toEqual({
      scopes: ['single', 'future', 'all'],
      dateChanged: false,
    })
  })

  it('同じ日のうちに時刻を変えても3つの範囲すべてを選べる', () => {
    // 2026-12-07 15:00 Asia/Tokyo
    expect(
      availability({ startAt: toDateTimeLocalValue('2026-12-07T06:00:00Z') }),
    ).toEqual({ scopes: ['single', 'future', 'all'], dateChanged: false })
  })

  it('繰り返し設定を変えると以降すべて・すべてだけを選べる', () => {
    expect(availability({ repeat: 'daily' })).toEqual({
      scopes: ['future', 'all'],
      dateChanged: false,
    })
  })

  it('繰り返さないに変えると以降すべてだけを選べる', () => {
    expect(availability({ repeat: 'none' })).toEqual({
      scopes: ['future'],
      dateChanged: false,
    })
  })

  it('繰り返し設定を変えずに日付を変えるとこの予定のみを選べる', () => {
    // 2026-12-08 10:00 Asia/Tokyo
    expect(
      availability({ startAt: toDateTimeLocalValue('2026-12-08T01:00:00Z') }),
    ).toEqual({ scopes: ['single'], dateChanged: true })
  })

  it('時刻の変更でもシリーズのタイムゾーンで日付が変わるとこの予定のみを選べる', () => {
    // 2026-12-07 23:30 Asia/Tokyo -> 2026-12-08 00:30 Asia/Tokyo
    // (the device may be in any zone; only the series zone decides the date)
    expect(
      getEditScopeAvailability({
        values: {
          ...initial,
          startAt: toDateTimeLocalValue('2026-12-07T15:30:00Z'),
        },
        initial,
        originalStartAt: '2026-12-07T14:30:00Z',
        timezone,
      }),
    ).toEqual({ scopes: ['single'], dateChanged: true })
  })

  it('繰り返し設定と日付を両方変えると以降すべて・すべてを選べる', () => {
    expect(
      availability({
        repeat: 'daily',
        startAt: toDateTimeLocalValue('2026-12-08T01:00:00Z'),
      }),
    ).toEqual({ scopes: ['future', 'all'], dateChanged: false })
  })
})

describe('getRepeatItems', () => {
  it('kept がなければ現在の開始日の選択肢とラベルを返す', () => {
    expect(getRepeatItems(local('2026-09-29'), null, t)).toEqual([
      { value: 'none', label: '繰り返さない' },
      { value: 'daily', label: '毎日' },
      { value: 'weekly', label: '毎週 火曜日' },
      { value: 'biweekly', label: '隔週 火曜日' },
      { value: 'monthly_day', label: '毎月 29日' },
      { value: 'monthly_nth_last', label: '毎月 最終火曜日' },
    ])
  })

  it('kept の値のラベルは元の開始日から作る', () => {
    // moved from Mon 2026-09-07 to Tue 2026-09-08
    const items = getRepeatItems(
      local('2026-09-08'),
      { option: 'weekly', parts: local('2026-09-07') },
      t,
    )
    expect(items.find((i) => i.value === 'weekly')?.label).toBe('毎週 月曜日')
    expect(items.find((i) => i.value === 'biweekly')?.label).toBe('隔週 火曜日')
  })

  it('kept の parts に現在の開始日を渡すと、そのラベルも現在の開始日から作る', () => {
    // the series' last-Tuesday pattern after the rule changed, start on the 2nd Tuesday
    const items = getRepeatItems(
      local('2026-09-08'),
      { option: 'monthly_nth_last', parts: local('2026-09-08') },
      t,
    )
    expect(items.at(-1)).toEqual({
      value: 'monthly_nth_last',
      label: '毎月 最終火曜日',
    })
  })

  it('現在の開始日の候補にない kept の値は末尾に加える', () => {
    // 2nd Monday moved to the 5th week
    const items = getRepeatItems(
      local('2026-09-29'),
      { option: 'monthly_nth_2', parts: local('2026-09-14') },
      t,
    )
    expect(items.map((i) => i.value)).toEqual([
      'none',
      'daily',
      'weekly',
      'biweekly',
      'monthly_day',
      'monthly_nth_last',
      'monthly_nth_2',
    ])
    expect(items.at(-1)?.label).toBe('毎月 第2月曜日')
  })
})

describe('toZonedDateString', () => {
  it('datetime-local の値を指定タイムゾーンの日付にする', () => {
    // 2026-09-22 15:30 UTC = 2026-09-23 00:30 Asia/Tokyo
    const value = toDateTimeLocalValue('2026-09-22T15:30:00Z')
    expect(toZonedDateString(value, 'Asia/Tokyo')).toBe('2026-09-23')
    expect(toZonedDateString(value, 'America/Los_Angeles')).toBe('2026-09-22')
  })

  it('解釈できない値は空文字を返す', () => {
    expect(toZonedDateString('', 'Asia/Tokyo')).toBe('')
  })
})
