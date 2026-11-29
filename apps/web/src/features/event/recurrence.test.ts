import i18next from 'i18next'
import { describe, expect, it } from 'vitest'
import {
  getRepeatOptions,
  monthlyNthCandidates,
  repeatOptionLabel,
  spanLimitDate,
  type RecurrenceFormValues,
  toRecurrenceSpec,
} from './recurrence'

const t = i18next.getFixedT('ja', 'event')
const tEn = i18next.getFixedT('en', 'event')

function local(value: string): Date {
  return new Date(`${value}T10:00`)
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
      'Monthly on the third Tuesday',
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
