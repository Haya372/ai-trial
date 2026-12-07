import i18n from 'i18next'
import { describe, expect, it } from 'vitest'
import type { EventResponse } from '../../api/generated'
import { formatSearchDateRange, splitByToday } from './searchResults'

function event(id: string, startAt: Date): EventResponse {
  return {
    id,
    title: id,
    description: null,
    startAt: startAt.toISOString(),
    endAt: new Date(startAt.getTime() + 60 * 60 * 1000).toISOString(),
    location: null,
    url: null,
    isSubscribed: false,
    subscriptionId: null,
    tags: [],
    recurringSeries: null,
  }
}

describe('splitByToday', () => {
  const todayStart = new Date(2026, 11, 7)
  const todayStartAt = todayStart.toISOString()

  it('todayStartAt ちょうどに始まる予定は今後の予定、1ミリ秒前に始まる予定は過去の予定に分ける', () => {
    const atStart = event('at-start', todayStart)
    const justBefore = event('just-before', new Date(todayStart.getTime() - 1))

    expect(splitByToday([atStart, justBefore], todayStartAt)).toEqual({
      upcoming: [atStart],
      past: [justBefore],
    })
  })

  it('APIの並び順をそれぞれのグループ内で保つ', () => {
    const later = event('later', new Date(2026, 11, 9))
    const sooner = event('sooner', new Date(2026, 11, 8))
    const recent = event('recent', new Date(2026, 11, 6))
    const older = event('older', new Date(2026, 11, 1))

    // 並べ替えないことを確かめるため、あえてAPIとは逆の順序で渡す
    const result = splitByToday([later, sooner, recent, older], todayStartAt)

    expect(result.upcoming.map((e) => e.id)).toEqual(['later', 'sooner'])
    expect(result.past.map((e) => e.id)).toEqual(['recent', 'older'])
  })

  it('該当のないグループは空配列を返す', () => {
    const future = event('future', new Date(2026, 11, 8))

    expect(splitByToday([future], todayStartAt)).toEqual({
      upcoming: [future],
      past: [],
    })
    expect(splitByToday([], todayStartAt)).toEqual({ upcoming: [], past: [] })
  })
})

describe('formatSearchDateRange', () => {
  const t = i18n.getFixedT('ja', 'calendar')

  it('開始と終了が同じ日なら日付を1回だけ表示する', () => {
    expect(
      formatSearchDateRange(
        t,
        new Date(2026, 11, 8, 10, 0).toISOString(),
        new Date(2026, 11, 8, 11, 5).toISOString(),
      ),
    ).toBe('2026/12/8(火) 10:00〜11:05')
  })

  it('日をまたぐ予定は終了側にも日付を表示する', () => {
    expect(
      formatSearchDateRange(
        t,
        new Date(2026, 10, 30, 23, 0).toISOString(),
        new Date(2026, 11, 1, 1, 30).toISOString(),
      ),
    ).toBe('2026/11/30(月) 23:00〜2026/12/1(火) 01:30')
  })

  it('年をまたぐ予定は終了側に翌年の日付を表示する', () => {
    expect(
      formatSearchDateRange(
        t,
        new Date(2026, 11, 31, 23, 0).toISOString(),
        new Date(2027, 0, 1, 0, 30).toISOString(),
      ),
    ).toBe('2026/12/31(木) 23:00〜2027/1/1(金) 00:30')
  })

  it('翌日0時ちょうどに終わる予定も日をまたぐ予定として表示する', () => {
    expect(
      formatSearchDateRange(
        t,
        new Date(2026, 11, 8, 23, 0).toISOString(),
        new Date(2026, 11, 9, 0, 0).toISOString(),
      ),
    ).toBe('2026/12/8(火) 23:00〜2026/12/9(水) 00:00')
  })

  it('曜日はすべての曜日で正しく表示する', () => {
    const labels = Array.from({ length: 7 }, (_, i) => {
      const start = new Date(2026, 11, 6 + i, 9, 0)
      return formatSearchDateRange(
        t,
        start.toISOString(),
        new Date(2026, 11, 6 + i, 10, 0).toISOString(),
      )
    })
    expect(labels.map((l) => l.match(/\((.)\)/)?.[1])).toEqual([
      '日',
      '月',
      '火',
      '水',
      '木',
      '金',
      '土',
    ])
  })
})
