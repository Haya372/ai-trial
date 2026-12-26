import i18n from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FreeBusySlot, FreeBusyViewResponse } from '../../api/generated'
import { buildFreeBusyView } from './view'

const t = i18n.getFixedT('ja', 'freebusy')

function response(
  overrides: Partial<FreeBusyViewResponse> = {},
): FreeBusyViewResponse {
  return {
    publisherDisplayName: '山田太郎',
    timezone: 'Asia/Tokyo',
    startMinute: 540,
    endMinute: 1080,
    days: [],
    ...overrides,
  }
}

function slot(
  startAt: string,
  endAt: string,
  status: FreeBusySlot['status'],
): FreeBusySlot {
  return { startAt, endAt, status }
}

function summarize(view: ReturnType<typeof buildFreeBusyView>) {
  return view.days.map((day) => ({
    heading: day.heading,
    slots: day.slots.map((s) => `${s.timeRange} ${s.status}`),
  }))
}

describe('buildFreeBusyView（リンクのタイムゾーンを解釈できる）', () => {
  beforeEach(() => {
    // The device's time zone differs from the link's, so a slot formatted in
    // the device's time zone would show different times.
    vi.stubEnv('TZ', 'America/New_York')
  })
  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('枠をリンクのタイムゾーンの時刻で表示し、日の見出しに日付と曜日を出す', () => {
    const view = buildFreeBusyView(
      response({
        days: [
          {
            date: '2027-01-04',
            slots: [
              slot('2027-01-04T00:00:00Z', '2027-01-04T01:30:00Z', 'free'),
              slot('2027-01-04T01:30:00Z', '2027-01-04T03:00:00Z', 'busy'),
              slot('2027-01-04T03:00:00Z', '2027-01-04T09:00:00Z', 'free'),
            ],
          },
          {
            date: '2027-01-05',
            slots: [
              slot('2027-01-05T00:00:00Z', '2027-01-05T09:00:00Z', 'free'),
            ],
          },
        ],
      }),
      t,
    )

    expect(view.timeZoneUnsupported).toBe(false)
    expect(summarize(view)).toEqual([
      {
        heading: '1月4日（月）',
        slots: ['9:00〜10:30 free', '10:30〜12:00 busy', '12:00〜18:00 free'],
      },
      { heading: '1月5日（火）', slots: ['9:00〜18:00 free'] },
    ])
  })

  it('時間帯の終了が24:00のとき、その日の最後の枠の終了だけを「24:00」と表示する', () => {
    const view = buildFreeBusyView(
      response({
        startMinute: 0,
        endMinute: 1440,
        days: [
          {
            date: '2027-01-04',
            slots: [
              slot('2027-01-03T15:00:00Z', '2027-01-04T03:00:00Z', 'free'),
              slot('2027-01-04T03:00:00Z', '2027-01-04T15:00:00Z', 'busy'),
            ],
          },
        ],
      }),
      t,
    )

    expect(summarize(view)).toEqual([
      {
        heading: '1月4日（月）',
        slots: ['0:00〜12:00 free', '12:00〜24:00 busy'],
      },
    ])
  })

  it('翌日の0:00がサマータイムでとばされる日も、最後の枠の終了を「24:00」と表示する', () => {
    // America/Santiago skips 2027-09-05 0:00, so the window ends at 1:00 (-03).
    const view = buildFreeBusyView(
      response({
        timezone: 'America/Santiago',
        endMinute: 1440,
        days: [
          {
            date: '2027-09-04',
            slots: [
              slot('2027-09-04T13:00:00Z', '2027-09-05T04:00:00Z', 'free'),
            ],
          },
        ],
      }),
      t,
    )

    expect(summarize(view)).toEqual([
      { heading: '9月4日（土）', slots: ['9:00〜24:00 free'] },
    ])
  })

  it('日と枠に一意な key を付ける', () => {
    const view = buildFreeBusyView(
      response({
        days: [
          {
            date: '2027-01-04',
            slots: [
              slot('2027-01-04T00:00:00Z', '2027-01-04T01:30:00Z', 'free'),
              slot('2027-01-04T01:30:00Z', '2027-01-04T09:00:00Z', 'busy'),
            ],
          },
        ],
      }),
      t,
    )

    expect(view.days[0].key).toBe('2027-01-04')
    expect(view.days[0].slots.map((s) => s.key)).toEqual([
      '2027-01-04T00:00:00Z',
      '2027-01-04T01:30:00Z',
    ])
  })
})

describe('buildFreeBusyView（リンクのタイムゾーンを解釈できない）', () => {
  beforeEach(() => {
    vi.stubEnv('TZ', 'Asia/Tokyo')
  })
  afterEach(() => {
    vi.unstubAllEnvs()
  })

  it('端末のタイムゾーンの日付でまとめ直し、0:00をまたぐ枠を分けて、翌日0:00に終わる枠を「24:00」と表示する', () => {
    const view = buildFreeBusyView(
      response({
        timezone: 'Invalid/Zone',
        days: [
          {
            date: '2027-01-04',
            slots: [
              slot('2027-01-04T00:00:00Z', '2027-01-04T14:00:00Z', 'free'),
              slot('2027-01-04T14:00:00Z', '2027-01-04T16:00:00Z', 'busy'),
            ],
          },
          {
            date: '2027-01-05',
            slots: [
              slot('2027-01-05T00:00:00Z', '2027-01-05T15:00:00Z', 'free'),
            ],
          },
        ],
      }),
      t,
    )

    expect(view.timeZoneUnsupported).toBe(true)
    expect(summarize(view)).toEqual([
      {
        heading: '1月4日（月）',
        slots: ['9:00〜23:00 free', '23:00〜24:00 busy'],
      },
      {
        heading: '1月5日（火）',
        slots: ['0:00〜1:00 busy', '9:00〜24:00 free'],
      },
    ])
    expect(view.days.map((d) => d.key)).toEqual(['2027-01-04', '2027-01-05'])
    const slotKeys = view.days.flatMap((d) => d.slots.map((s) => s.key))
    expect(new Set(slotKeys).size).toBe(slotKeys.length)
  })

  it('時間帯の終了が24:00でも、端末のタイムゾーンで翌日0:00に終わらない枠は「24:00」と表示しない', () => {
    const view = buildFreeBusyView(
      response({
        timezone: 'Invalid/Zone',
        startMinute: 0,
        endMinute: 1440,
        days: [
          {
            date: '2027-01-04',
            slots: [
              slot('2027-01-04T00:00:00Z', '2027-01-04T03:00:00Z', 'free'),
            ],
          },
        ],
      }),
      t,
    )

    expect(summarize(view)).toEqual([
      { heading: '1月4日（月）', slots: ['9:00〜12:00 free'] },
    ])
  })
})
