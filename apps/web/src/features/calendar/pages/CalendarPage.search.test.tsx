import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { EventResponse } from '../../../api/generated'

// 検索結果パネルは実物を使い、検索APIだけをモックして、CalendarPage での
// パネルの切り替え・詳細モーダルとの接続・再取得の流れを検証する

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    MonthCalendar: vi.fn(({ events, onEventClick }) => (
      <div data-testid="month-calendar">
        {events.map((e: { id: string; title: string }) => (
          <button key={e.id} onClick={() => onEventClick(e)}>
            カレンダー:{e.title}
          </button>
        ))}
      </div>
    )),
    WeekCalendar: vi.fn(() => <div data-testid="week-calendar" />),
  }
})

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, searchEvents: vi.fn() }
})

vi.mock('../../../hooks/useEventsQuery', () => ({
  useEventsQuery: vi.fn(() => ({
    data: { events: [] },
    isPending: false,
    isError: false,
  })),
}))

vi.mock('../../tag/components/TagFilterButton', () => ({
  default: vi.fn(({ onChange }) => (
    <button onClick={() => onChange('tag-1')}>タグ1で絞り込む</button>
  )),
}))

vi.mock('../../tag/hooks/useTagsQuery', () => ({
  useTagsQuery: vi.fn(() => ({ data: undefined })),
}))

vi.mock('../../tag/components/TagManagementButton', () => ({
  default: vi.fn(() => null),
}))

vi.mock('../../timeline/components/TodayTimelinePanel', () => ({
  default: vi.fn(({ onEventClick }) => (
    <div data-testid="today-timeline-panel">
      <button
        onClick={() =>
          onEventClick({
            id: 'timeline-event',
            title: 'タイムラインの予定',
            description: null,
            startAt: new Date(2026, 11, 7, 18, 0).toISOString(),
            endAt: new Date(2026, 11, 7, 19, 0).toISOString(),
            location: null,
            url: null,
            isSubscribed: false,
            subscriptionId: null,
            tags: [],
            recurringSeries: null,
          })
        }
      >
        タイムライン:タイムラインの予定
      </button>
    </div>
  )),
}))

vi.mock('../components/EventDetailModal', () => ({
  default: vi.fn(({ open, event, onShowDay }) =>
    open && event ? (
      <div data-testid="event-detail-modal">
        event:{event.id}
        {onShowDay && (
          <button onClick={() => onShowDay(event)}>この日を表示</button>
        )}
      </div>
    ) : null,
  ),
}))

// ルーターを用意せずに描画するため、Link はリンク先だけを持つ a 要素に置き換える
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ to, children }: { to: string; children: ReactNode }) => (
      <a href={to}>{children}</a>
    ),
  }
})

import { MonthCalendar, WeekCalendar } from '@repo/ui'
import { searchEvents } from '../../../api/generated'
import { useEventsQuery } from '../../../hooks/useEventsQuery'
import { eventsKeys } from '../../../lib/queryKeys'
import { useCalendarStore } from '../../../stores/calendarStore'
import { CALENDAR_VIEW } from '../constants'
import CalendarPage from './CalendarPage'

const now = new Date(2026, 11, 7, 15, 30)
const todayStartAt = new Date(2026, 11, 7).toISOString()

function makeEvent(overrides: Partial<EventResponse>): EventResponse {
  return {
    id: 'event-1',
    title: '定例MTG',
    description: null,
    startAt: new Date(2026, 11, 8, 10, 0).toISOString(),
    endAt: new Date(2026, 11, 8, 11, 0).toISOString(),
    location: null,
    url: null,
    isSubscribed: false,
    subscriptionId: null,
    tags: [],
    recurringSeries: null,
    ...overrides,
  }
}

function ok(events: EventResponse[]) {
  return {
    data: { events, hasMore: false },
    status: 200,
    headers: new Headers(),
  } as never
}

let queryClient: QueryClient

function renderPage() {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
  render(<CalendarPage />, { wrapper })
}

function search(keyword: string) {
  fireEvent.change(screen.getByRole('textbox', { name: '予定を検索' }), {
    target: { value: keyword },
  })
  fireEvent.click(screen.getByRole('button', { name: '検索' }))
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(now)
  vi.mocked(searchEvents).mockReset()
  vi.mocked(useEventsQuery)
    .mockReset()
    .mockReturnValue({
      data: { events: [] },
      isPending: false,
      isError: false,
    } as never)
  vi.mocked(MonthCalendar).mockClear()
  vi.mocked(WeekCalendar).mockClear()
  useCalendarStore.setState({ view: CALENDAR_VIEW.MONTH, currentDate: now })
})

afterEach(() => {
  vi.useRealTimers()
})

describe('CalendarPage 予定検索', () => {
  it('検索すると今日のタイムラインパネルを検索結果パネルに切り替え、前後の空白を除いたキーワードと今日の0時で検索する', async () => {
    vi.mocked(searchEvents).mockResolvedValue(ok([makeEvent({})]))
    renderPage()
    expect(screen.getByTestId('today-timeline-panel')).toBeInTheDocument()

    search('  定例  ')

    expect(
      await screen.findByRole('heading', { name: '「定例」の検索結果（1件）' }),
    ).toBeInTheDocument()
    expect(screen.queryByTestId('today-timeline-panel')).not.toBeInTheDocument()
    expect(searchEvents).toHaveBeenCalledWith({ q: '定例', todayStartAt })
  })

  it('タグで絞り込み中でもタグを指定せずに検索する', async () => {
    vi.mocked(searchEvents).mockResolvedValue(ok([]))
    renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'タグ1で絞り込む' }))

    search('定例')

    await screen.findByText('「定例」に一致する予定はありません')
    expect(searchEvents).toHaveBeenCalledWith({ q: '定例', todayStartAt })
  })

  it('「閉じる」で今日のタイムラインパネルに戻し、検索欄のキーワードは残す', async () => {
    vi.mocked(searchEvents).mockResolvedValue(ok([]))
    renderPage()
    search('定例')
    await screen.findByText('「定例」に一致する予定はありません')

    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))

    expect(screen.getByTestId('today-timeline-panel')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: '予定を検索' })).toHaveValue(
      '定例',
    )
  })

  it('検索結果の予定をクリックすると、その予定の詳細モーダルを開く', async () => {
    vi.mocked(searchEvents).mockResolvedValue(
      ok([makeEvent({ id: 'found', title: '定例MTG' })]),
    )
    renderPage()
    search('定例')

    fireEvent.click(await screen.findByRole('button', { name: /定例MTG/ }))

    expect(screen.getByTestId('event-detail-modal')).toHaveTextContent(
      'event:found',
    )
  })

  it('キーワードを変えて再検索すると、前の結果を出さずに新しい結果を表示する', async () => {
    vi.mocked(searchEvents).mockResolvedValueOnce(
      ok([makeEvent({ id: 'a', title: '定例MTG' })]),
    )
    renderPage()
    search('定例')
    await screen.findByRole('button', { name: /定例MTG/ })

    vi.mocked(searchEvents).mockReturnValueOnce(new Promise(() => {}))
    search('レビュー')

    expect(await screen.findByText('検索中...')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /定例MTG/ }),
    ).not.toBeInTheDocument()
  })

  it('同じキーワードで再検索すると、キャッシュを出さずに検索し直す', async () => {
    vi.mocked(searchEvents)
      .mockResolvedValueOnce(ok([makeEvent({ id: 'old', title: '古い定例' })]))
      .mockResolvedValueOnce(
        ok([makeEvent({ id: 'new', title: '新しい定例' })]),
      )
    renderPage()
    search('定例')
    await screen.findByRole('button', { name: /古い定例/ })

    search('定例')

    expect(
      await screen.findByRole('button', { name: /新しい定例/ }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /古い定例/ }),
    ).not.toBeInTheDocument()
    expect(searchEvents).toHaveBeenCalledTimes(2)
  })

  it('予定関連のクエリが無効化されると、表示中の検索結果を再取得する', async () => {
    vi.mocked(searchEvents)
      .mockResolvedValueOnce(ok([makeEvent({ id: 'old', title: '古い定例' })]))
      .mockResolvedValueOnce(ok([]))
    renderPage()
    search('定例')
    await screen.findByRole('button', { name: /古い定例/ })

    await act(() => queryClient.invalidateQueries({ queryKey: eventsKeys.all }))

    expect(
      await screen.findByText('「定例」に一致する予定はありません'),
    ).toBeInTheDocument()
    expect(searchEvents).toHaveBeenCalledTimes(2)
  })

  describe('この日を表示', () => {
    // 2026-12-07 15:30 を表示中に、翌月の予定を検索結果から開く
    const target = makeEvent({
      id: 'target',
      title: '年明けの定例',
      startAt: new Date(2027, 0, 13, 23, 30).toISOString(),
      endAt: new Date(2027, 0, 14, 0, 30).toISOString(),
    })

    async function openFromSearch() {
      vi.mocked(searchEvents).mockResolvedValue(ok([target]))
      search('定例')
      fireEvent.click(
        await screen.findByRole('button', { name: /年明けの定例/ }),
      )
    }

    function lastWeekCalendarDate(): Date {
      const calls = vi.mocked(WeekCalendar).mock.calls
      return calls[calls.length - 1][0].currentDate
    }

    it('検索結果から開いた詳細モーダルに「この日を表示」を表示する', async () => {
      renderPage()
      await openFromSearch()

      expect(
        screen.getByRole('button', { name: 'この日を表示' }),
      ).toBeInTheDocument()
    })

    it('今日のタイムラインから開いた詳細モーダルには「この日を表示」を表示しない', () => {
      renderPage()

      fireEvent.click(
        screen.getByRole('button', { name: 'タイムライン:タイムラインの予定' }),
      )

      expect(screen.getByTestId('event-detail-modal')).toHaveTextContent(
        'event:timeline-event',
      )
      expect(
        screen.queryByRole('button', { name: 'この日を表示' }),
      ).not.toBeInTheDocument()
    })

    it('カレンダーから開いた詳細モーダルには「この日を表示」を表示しない', () => {
      vi.mocked(useEventsQuery).mockReturnValue({
        data: { events: [makeEvent({ id: 'cal', title: 'カレンダーの予定' })] },
        isPending: false,
        isError: false,
      } as never)
      renderPage()

      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダー:カレンダーの予定' }),
      )

      expect(screen.getByTestId('event-detail-modal')).toHaveTextContent(
        'event:cal',
      )
      expect(
        screen.queryByRole('button', { name: 'この日を表示' }),
      ).not.toBeInTheDocument()
    })

    it('検索結果から開いたあとカレンダーから開き直すと「この日を表示」を表示しない', async () => {
      vi.mocked(useEventsQuery).mockReturnValue({
        data: { events: [makeEvent({ id: 'cal', title: 'カレンダーの予定' })] },
        isPending: false,
        isError: false,
      } as never)
      renderPage()
      await openFromSearch()

      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダー:カレンダーの予定' }),
      )

      expect(screen.getByTestId('event-detail-modal')).toHaveTextContent(
        'event:cal',
      )
      expect(
        screen.queryByRole('button', { name: 'この日を表示' }),
      ).not.toBeInTheDocument()
    })

    it('月ビュー表示中にクリックすると、モーダルを閉じて週ビューで予定の開始日を含む週を表示し、検索結果パネルは残す', async () => {
      renderPage()
      await openFromSearch()

      fireEvent.click(screen.getByRole('button', { name: 'この日を表示' }))

      expect(screen.queryByTestId('event-detail-modal')).not.toBeInTheDocument()
      expect(screen.queryByTestId('month-calendar')).not.toBeInTheDocument()
      expect(screen.getByTestId('week-calendar')).toBeInTheDocument()
      expect(lastWeekCalendarDate()).toEqual(new Date(target.startAt))
      expect(useEventsQuery).toHaveBeenLastCalledWith(
        new Date(2027, 0, 10),
        new Date(2027, 0, 17),
        null,
      )
      expect(
        screen.getByRole('heading', { name: '「定例」の検索結果（1件）' }),
      ).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: /年明けの定例/ }),
      ).toBeInTheDocument()
    })

    it('週ビュー表示中にクリックすると、予定の開始日を含む週に移動する', async () => {
      useCalendarStore.setState({ view: CALENDAR_VIEW.WEEK, currentDate: now })
      renderPage()
      await openFromSearch()

      fireEvent.click(screen.getByRole('button', { name: 'この日を表示' }))

      expect(screen.getByTestId('week-calendar')).toBeInTheDocument()
      expect(lastWeekCalendarDate()).toEqual(new Date(target.startAt))
    })

    it('タグで絞り込み中にクリックすると、絞り込みを解除して予定を取得する', async () => {
      renderPage()
      fireEvent.click(screen.getByRole('button', { name: 'タグ1で絞り込む' }))
      expect(useEventsQuery).toHaveBeenLastCalledWith(
        expect.any(Date),
        expect.any(Date),
        'tag-1',
      )
      await openFromSearch()

      fireEvent.click(screen.getByRole('button', { name: 'この日を表示' }))

      expect(useEventsQuery).toHaveBeenLastCalledWith(
        new Date(2027, 0, 10),
        new Date(2027, 0, 17),
        null,
      )
    })
  })
})
