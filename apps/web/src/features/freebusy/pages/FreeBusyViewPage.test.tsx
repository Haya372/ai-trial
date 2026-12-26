import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FreeBusyViewResponse } from '../../../api/generated'
import { getFreeBusy } from '../../../api/generated'
import FreeBusyViewPage from './FreeBusyViewPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, getFreeBusy: vi.fn() }
})

const FETCH_ERROR = '空き時間を取得できませんでした。'
const INVALID_TITLE = 'このリンクは無効です'

const view: FreeBusyViewResponse = {
  publisherDisplayName: '山田太郎',
  timezone: 'Asia/Tokyo',
  startMinute: 540,
  endMinute: 1080,
  days: [
    {
      date: '2027-01-04',
      slots: [
        {
          startAt: '2027-01-04T00:00:00Z',
          endAt: '2027-01-04T01:30:00Z',
          status: 'free',
        },
        {
          startAt: '2027-01-04T01:30:00Z',
          endAt: '2027-01-04T09:00:00Z',
          status: 'busy',
        },
      ],
    },
    {
      date: '2027-01-05',
      slots: [
        {
          startAt: '2027-01-05T00:00:00Z',
          endAt: '2027-01-05T09:00:00Z',
          status: 'free',
        },
      ],
    },
  ],
}

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage() {
  const onUnauthorized = vi.fn()
  const queryClient = new QueryClient()
  render(<FreeBusyViewPage token="tok_123" onUnauthorized={onUnauthorized} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
  return { onUnauthorized }
}

beforeEach(() => {
  vi.clearAllMocks()
})

afterEach(() => {
  vi.unstubAllEnvs()
})

describe('FreeBusyViewPage', () => {
  it('取得中は読み込み中を表示する', () => {
    vi.mocked(getFreeBusy).mockReturnValue(new Promise(() => {}))

    renderPage()

    expect(screen.getByText('読み込み中...')).toBeInTheDocument()
  })

  it('発行者の空き時間を、タイムゾーンと日ごとの枠で表示する', async () => {
    vi.mocked(getFreeBusy).mockResolvedValue(response(200, view))

    renderPage()

    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: '山田太郎さんの空き時間',
      }),
    ).toBeInTheDocument()
    expect(
      screen.getByText('時刻はAsia/Tokyoで表示しています。'),
    ).toBeInTheDocument()

    const day1 = screen.getByRole('region', { name: '1月4日（月）' })
    const items1 = within(day1).getAllByRole('listitem')
    expect(items1.map((i) => i.textContent)).toEqual([
      '9:00〜10:30空き',
      '10:30〜18:00埋まり',
    ])
    const day2 = screen.getByRole('region', { name: '1月5日（火）' })
    expect(
      within(day2)
        .getAllByRole('listitem')
        .map((i) => i.textContent),
    ).toEqual(['9:00〜18:00空き'])
  })

  it('表示できる日がないときは、見出しの下に「表示できる空き時間はありません。」を表示する', async () => {
    vi.mocked(getFreeBusy).mockResolvedValue(
      response(200, { ...view, days: [] }),
    )

    renderPage()

    expect(
      await screen.findByText('表示できる空き時間はありません。'),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { level: 1, name: '山田太郎さんの空き時間' }),
    ).toBeInTheDocument()
    expect(screen.queryAllByRole('region')).toHaveLength(0)
  })

  it('リンクのタイムゾーンを解釈できないときは、端末のタイムゾーンで表示している旨を出す', async () => {
    vi.stubEnv('TZ', 'Asia/Tokyo')
    vi.mocked(getFreeBusy).mockResolvedValue(
      response(200, { ...view, timezone: 'Invalid/Zone' }),
    )

    renderPage()

    expect(
      await screen.findByText(
        'このリンクは Invalid/Zone で発行されていますが、お使いの環境で解釈できないため端末のタイムゾーンで表示しています。',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByText(/^時刻は/)).not.toBeInTheDocument()
    expect(
      screen.getByRole('region', { name: '1月4日（月）' }),
    ).toBeInTheDocument()
  })

  it.each([404, 410])('%i のときは無効なリンクの表示にする', async (status) => {
    vi.mocked(getFreeBusy).mockResolvedValue(
      response(status, { code: 'NOT_FOUND', message: 'not found' }),
    )

    renderPage()

    expect(
      await screen.findByRole('heading', { level: 1, name: INVALID_TITLE }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'リンクが無効にされたか、有効期限が過ぎています。発行した人に新しいリンクを依頼してください。',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
  })

  it('500 のときは取得失敗を表示し、「再読み込み」で取得し直す', async () => {
    vi.mocked(getFreeBusy)
      .mockResolvedValueOnce(
        response(500, { code: 'INTERNAL_ERROR', message: 'error' }),
      )
      .mockResolvedValueOnce(response(200, view))

    renderPage()

    expect(await screen.findByText(FETCH_ERROR)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: '山田太郎さんの空き時間',
      }),
    ).toBeInTheDocument()
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
    expect(getFreeBusy).toHaveBeenCalledTimes(2)
  })

  it('401 のときは onUnauthorized を呼び、取得失敗を表示しない', async () => {
    vi.mocked(getFreeBusy).mockResolvedValue(
      response(401, { code: 'UNAUTHORIZED', message: 'unauthorized' }),
    )

    const { onUnauthorized } = renderPage()

    await vi.waitFor(() => expect(onUnauthorized).toHaveBeenCalledTimes(1))
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
    expect(screen.queryByText(INVALID_TITLE)).not.toBeInTheDocument()
  })
})
