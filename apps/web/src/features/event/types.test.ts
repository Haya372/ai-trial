import i18next from 'i18next'
import { describe, expect, it } from 'vitest'
import { createEventFormSchema, createQuickRegistrationSchema } from './types'
import { toDateTimeLocalValue } from './utils'

const t = i18next.getFixedT('ja', 'event')
const eventFormSchema = createEventFormSchema(t)
const quickRegistrationSchema = createQuickRegistrationSchema(t)

const validData = {
  title: '定例ミーティング',
  startAt: '2026-09-22T10:00',
  endAt: '2026-09-22T11:00',
  description: '',
  location: '',
  url: '',
  tagIds: [],
  repeat: 'none' as const,
  endType: 'indefinite' as const,
  untilDate: '',
  count: '',
}

function messagesOf(data: unknown, field: string): string[] {
  const result = eventFormSchema.safeParse(data)
  if (result.success) return []
  return result.error.issues
    .filter((issue) => issue.path[0] === field)
    .map((issue) => issue.message)
}

describe('eventFormSchema', () => {
  it('必須項目が揃っていれば成功する', () => {
    const result = eventFormSchema.safeParse(validData)
    expect(result.success).toBe(true)
  })

  it('タイトルが空の場合はエラーになる', () => {
    const result = eventFormSchema.safeParse({ ...validData, title: '' })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues.some((i) => i.path[0] === 'title')).toBe(true)
    }
  })

  it('終了日時が開始日時と同時刻の場合はエラーになる', () => {
    const result = eventFormSchema.safeParse({
      ...validData,
      startAt: '2026-09-22T10:00',
      endAt: '2026-09-22T10:00',
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues.some((i) => i.path[0] === 'endAt')).toBe(true)
    }
  })

  it('終了日時が開始日時より前の場合はエラーになる', () => {
    const result = eventFormSchema.safeParse({
      ...validData,
      startAt: '2026-09-22T10:00',
      endAt: '2026-09-22T09:00',
    })
    expect(result.success).toBe(false)
  })

  it('終了日時が開始日時より後であれば成功する', () => {
    const result = eventFormSchema.safeParse({
      ...validData,
      startAt: '2026-09-22T10:00',
      endAt: '2026-09-22T10:01',
    })
    expect(result.success).toBe(true)
  })

  it('メモ・場所・URLは任意項目で省略できる', () => {
    const result = eventFormSchema.safeParse({
      title: '定例ミーティング',
      startAt: '2026-09-22T10:00',
      endAt: '2026-09-22T11:00',
      tagIds: [],
      repeat: 'none',
      endType: 'indefinite',
      untilDate: '',
      count: '',
    })
    expect(result.success).toBe(true)
  })

  it('タグが5件なら成功する', () => {
    const result = eventFormSchema.safeParse({
      ...validData,
      tagIds: ['t1', 't2', 't3', 't4', 't5'],
    })
    expect(result.success).toBe(true)
  })

  it('タグが6件以上の場合はエラーになる', () => {
    const result = eventFormSchema.safeParse({
      ...validData,
      tagIds: ['t1', 't2', 't3', 't4', 't5', 't6'],
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues[0].message).toBe(
        'タグは1つの予定に5個まで付与できます',
      )
    }
  })

  describe('繰り返し', () => {
    const weekly = { ...validData, repeat: 'weekly' as const }

    it('繰り返さないときは終了条件を検査しない', () => {
      const result = eventFormSchema.safeParse({
        ...validData,
        endType: 'count',
        count: '',
      })
      expect(result.success).toBe(true)
    })

    it('無期限なら成功する', () => {
      expect(eventFormSchema.safeParse(weekly).success).toBe(true)
    })

    it('終了日が空の場合はエラーになる', () => {
      expect(
        messagesOf({ ...weekly, endType: 'until_date' }, 'untilDate'),
      ).toEqual(['終了日を入力してください'])
    })

    it('終了日が開始日より前の場合はエラーになる', () => {
      expect(
        messagesOf(
          { ...weekly, endType: 'until_date', untilDate: '2026-09-21' },
          'untilDate',
        ),
      ).toEqual(['終了日は開始日以降に設定してください'])
    })

    it('終了日が開始日から2年を超える場合はエラーになる', () => {
      expect(
        messagesOf(
          { ...weekly, endType: 'until_date', untilDate: '2028-09-23' },
          'untilDate',
        ),
      ).toEqual(['終了日は開始日から2年以内に設定してください'])
    })

    it.each(['2026-09-22', '2028-09-22'])(
      '終了日が %s なら成功する',
      (untilDate) => {
        expect(
          eventFormSchema.safeParse({
            ...weekly,
            endType: 'until_date',
            untilDate,
          }).success,
        ).toBe(true)
      },
    )

    it('開始日時が空の場合は終了日の範囲を検査しない', () => {
      expect(
        messagesOf(
          {
            ...weekly,
            startAt: '',
            endType: 'until_date',
            untilDate: '2026-10-01',
          },
          'untilDate',
        ),
      ).toEqual([])
    })

    it('回数が空の場合はエラーになる', () => {
      expect(messagesOf({ ...weekly, endType: 'count' }, 'count')).toEqual([
        '回数を入力してください',
      ])
    })

    it.each(['1', '2.5', 'abc'])('回数が %s の場合はエラーになる', (count) => {
      expect(
        messagesOf({ ...weekly, endType: 'count', count }, 'count'),
      ).toEqual(['回数は2以上の整数で入力してください'])
    })

    it('回数が2なら成功する', () => {
      expect(
        eventFormSchema.safeParse({ ...weekly, endType: 'count', count: '2' })
          .success,
      ).toBe(true)
    })
  })
})

describe('eventFormSchema（繰り返し予定の回の編集）', () => {
  const initialRecurrence = {
    repeat: 'weekly' as const,
    endType: 'count' as const,
    untilDate: '',
    count: '1',
  }
  const schema = createEventFormSchema(t, {
    recurrenceTimezone: 'Asia/Tokyo',
    initialRecurrence,
  })
  const data = { ...validData, ...initialRecurrence }

  it('シリーズの設定のままなら回数1でも終了条件を検査しない', () => {
    expect(schema.safeParse(data).success).toBe(true)
  })

  it('繰り返し設定を変えると終了条件を検査する', () => {
    const result = schema.safeParse({ ...data, repeat: 'daily' })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues.map((i) => i.message)).toContain(
        '回数は2以上の整数で入力してください',
      )
    }
  })

  it('繰り返し設定を変えたとき、開始日に当てはまらない第N曜日はエラーにする', () => {
    const lastTuesday = createEventFormSchema(t, {
      recurrenceTimezone: 'Asia/Tokyo',
      initialRecurrence: { ...initialRecurrence, repeat: 'monthly_nth_last' },
    })
    // 2026-09-08 10:00 in Asia/Tokyo is the 2nd Tuesday
    const start = {
      startAt: toDateTimeLocalValue('2026-09-08T01:00:00Z'),
      endAt: toDateTimeLocalValue('2026-09-08T02:00:00Z'),
    }
    const changed = lastTuesday.safeParse({
      ...data,
      ...start,
      repeat: 'monthly_nth_last',
      endType: 'indefinite',
    })
    expect(changed.success).toBe(false)
    if (!changed.success) {
      expect(
        changed.error.issues.filter((i) => i.path[0] === 'repeat'),
      ).toHaveLength(1)
    }
    const unchanged = lastTuesday.safeParse({
      ...data,
      ...start,
      repeat: 'monthly_nth_last',
    })
    expect(unchanged.success).toBe(true)
  })

  it('終了日の検査の開始日は繰り返しのタイムゾーンの日付にする', () => {
    // 2026-09-23 00:30 in Asia/Tokyo, 2026-09-22 08:30 in America/Los_Angeles
    const startAt = toDateTimeLocalValue('2026-09-22T15:30:00Z')
    const endAt = toDateTimeLocalValue('2026-09-22T16:30:00Z')
    const until = {
      ...data,
      startAt,
      endAt,
      endType: 'until_date' as const,
      untilDate: '2026-09-22',
      count: '',
    }
    const options = (recurrenceTimezone: string) => ({
      recurrenceTimezone,
      initialRecurrence: null,
    })
    expect(
      createEventFormSchema(t, options('Asia/Tokyo')).safeParse(until).success,
    ).toBe(false)
    expect(
      createEventFormSchema(t, options('America/Los_Angeles')).safeParse(until)
        .success,
    ).toBe(true)
  })
})

describe('quickRegistrationSchema', () => {
  it('タイトルがあれば成功する', () => {
    const result = quickRegistrationSchema.safeParse({ title: '仮予定' })
    expect(result.success).toBe(true)
  })

  it('タイトルが空の場合はエラーになる', () => {
    const result = quickRegistrationSchema.safeParse({ title: '' })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(result.error.issues[0]?.message).toBe('タイトルを入力してください')
    }
  })
})
