import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { EventResponse } from '../../../api/generated'
import { eventsKeys } from '../../../lib/queryKeys'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, searchEvents: vi.fn() }
})

import { searchEvents } from '../../../api/generated'
import EventSearchPanel from './EventSearchPanel'

const todayStartAt = new Date(2026, 11, 7).toISOString()

let queryClient: QueryClient

function createWrapper() {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

function event(overrides: Partial<EventResponse>): EventResponse {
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

function resolveSearch(events: EventResponse[], hasMore = false) {
  vi.mocked(searchEvents).mockResolvedValue({
    data: { events, hasMore },
    status: 200,
    headers: new Headers(),
  } as never)
}

function renderPanel(
  props: Partial<Parameters<typeof EventSearchPanel>[0]> = {},
) {
  const onClose = vi.fn()
  const onEventClick = vi.fn()
  render(
    <EventSearchPanel
      q="定例"
      todayStartAt={todayStartAt}
      onClose={onClose}
      onEventClick={onEventClick}
      {...props}
    />,
    { wrapper: createWrapper() },
  )
  return { onClose, onEventClick }
}

describe('EventSearchPanel', () => {
  beforeEach(() => {
    vi.mocked(searchEvents).mockReset()
  })

  it('キーワードと todayStartAt を指定して検索する', async () => {
    resolveSearch([])

    renderPanel()

    await screen.findByText('「定例」に一致する予定はありません')
    expect(searchEvents).toHaveBeenCalledWith({ q: '定例', todayStartAt })
  })

  it('検索中はローディングを表示し、件数を出さない', () => {
    vi.mocked(searchEvents).mockReturnValue(new Promise(() => {}))

    renderPanel()

    expect(screen.getByText('検索中...')).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: '「定例」の検索結果' }),
    ).toBeInTheDocument()
  })

  it('検索結果の件数を見出しに表示する', async () => {
    resolveSearch([event({ id: 'a' }), event({ id: 'b' })])

    renderPanel()

    expect(
      await screen.findByRole('heading', { name: '「定例」の検索結果（2件）' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByText(
        '表示しているのは先頭の100件です。キーワードを変えて絞り込んでください',
      ),
    ).not.toBeInTheDocument()
  })

  it('hasMore のときは件数を「100件以上」とし、一覧の末尾に絞り込みを促す文言を表示する', async () => {
    resolveSearch([event({})], true)

    renderPanel()

    expect(
      await screen.findByRole('heading', {
        name: '「定例」の検索結果（100件以上）',
      }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        '表示しているのは先頭の100件です。キーワードを変えて絞り込んでください',
      ),
    ).toBeInTheDocument()
  })

  it('エラー時は失敗の文言を表示する', async () => {
    vi.mocked(searchEvents).mockResolvedValue({
      data: { code: 'INTERNAL_ERROR', message: 'Internal server error' },
      status: 500,
      headers: new Headers(),
    } as never)

    renderPanel()

    expect(
      await screen.findByText('検索に失敗しました。もう一度お試しください'),
    ).toBeInTheDocument()
  })

  it('ネットワークエラーでも失敗の文言を表示する', async () => {
    vi.mocked(searchEvents).mockRejectedValue(new TypeError('Failed to fetch'))

    renderPanel()

    expect(
      await screen.findByText('検索に失敗しました。もう一度お試しください'),
    ).toBeInTheDocument()
  })

  it('表示中の結果の再取得に失敗しても、表示中の結果と件数を残す', async () => {
    resolveSearch([event({ title: '定例MTG' })])
    renderPanel()
    await screen.findByRole('button', { name: /定例MTG/ })

    vi.mocked(searchEvents).mockRejectedValue(new TypeError('Failed to fetch'))
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: eventsKeys.all })
      // TanStack Query batches observer notifications on the next tick.
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(
      queryClient.getQueryState(eventsKeys.search('定例', todayStartAt))
        ?.status,
    ).toBe('error')

    expect(screen.getByRole('button', { name: /定例MTG/ })).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: '「定例」の検索結果（1件）' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByText('検索に失敗しました。もう一度お試しください'),
    ).not.toBeInTheDocument()
  })

  it('結果を「今後の予定」「過去の予定」に分け、それぞれの日時を表示する', async () => {
    resolveSearch([
      event({ id: 'future', title: '定例MTG' }),
      event({
        id: 'past',
        title: '定例レビュー',
        startAt: new Date(2026, 10, 30, 23, 0).toISOString(),
        endAt: new Date(2026, 11, 1, 1, 0).toISOString(),
      }),
    ])

    renderPanel()

    const upcoming = await screen.findByRole('region', { name: '今後の予定' })
    const past = screen.getByRole('region', { name: '過去の予定' })
    expect(within(upcoming).getByText('定例MTG')).toBeInTheDocument()
    expect(
      within(upcoming).getByText('2026/12/8(火) 10:00〜11:00'),
    ).toBeInTheDocument()
    expect(within(past).getByText('定例レビュー')).toBeInTheDocument()
    expect(
      within(past).getByText('2026/11/30(月) 23:00〜2026/12/1(火) 01:00'),
    ).toBeInTheDocument()
  })

  it('該当のない見出しは表示しない', async () => {
    resolveSearch([event({})])

    renderPanel()

    await screen.findByRole('region', { name: '今後の予定' })
    expect(
      screen.queryByRole('region', { name: '過去の予定' }),
    ).not.toBeInTheDocument()
  })

  it('繰り返し予定にだけ繰り返しアイコンを付ける', async () => {
    resolveSearch([
      event({
        id: 'recurring',
        title: '週次定例',
        recurringSeries: {
          id: 'series-1',
          pattern: { type: 'weekly' },
          end: { type: 'count', count: 10 },
          timezone: 'Asia/Tokyo',
        },
      }),
      event({ id: 'single', title: '単発の定例' }),
    ])

    renderPanel()

    const recurring = await screen.findByRole('button', { name: /週次定例/ })
    const single = screen.getByRole('button', { name: /単発の定例/ })
    expect(within(recurring).getByLabelText('繰り返し予定')).toBeInTheDocument()
    expect(
      within(single).queryByLabelText('繰り返し予定'),
    ).not.toBeInTheDocument()
  })

  it('予定をクリックすると、その予定を onEventClick に渡す', async () => {
    const target = event({ id: 'target', title: '定例MTG' })
    resolveSearch([target])

    const { onEventClick } = renderPanel()
    fireEvent.click(await screen.findByRole('button', { name: /定例MTG/ }))

    expect(onEventClick).toHaveBeenCalledWith(target)
  })

  it('「閉じる」ボタンで onClose を呼ぶ', async () => {
    resolveSearch([])

    const { onClose } = renderPanel()
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))

    expect(onClose).toHaveBeenCalled()
  })

  it('長いタイトルは title 属性で全文を確認できる', async () => {
    const title = '定例'.repeat(40)
    resolveSearch([event({ title })])

    renderPanel()

    expect(await screen.findByTitle(title)).toBeInTheDocument()
  })
})
