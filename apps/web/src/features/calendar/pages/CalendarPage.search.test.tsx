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
    MonthCalendar: vi.fn(() => <div data-testid="month-calendar" />),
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
  default: vi.fn(() => <div data-testid="today-timeline-panel" />),
}))

vi.mock('../components/EventDetailModal', () => ({
  default: vi.fn(({ open, event }) =>
    open && event ? (
      <div data-testid="event-detail-modal">event:{event.id}</div>
    ) : null,
  ),
}))

import { searchEvents } from '../../../api/generated'
import { eventsKeys } from '../../../lib/queryKeys'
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
})
