import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createBrowserHistory,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getFreeBusy, getMe } from '../api/generated'
import { routeTree } from '../routeTree.gen'
import { useAuthStore } from '../stores/auth'

vi.mock('../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/generated')>()
  return { ...actual, getFreeBusy: vi.fn(), getMe: vi.fn() }
})

const unauthorized = {
  status: 401,
  data: { code: 'UNAUTHORIZED', message: 'unauthorized' },
  headers: new Headers(),
} as never

function renderAt(url: string) {
  window.history.replaceState(null, '', url)
  const router = createRouter({ routeTree, history: createBrowserHistory() })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  // jsdom は scrollTo を実装していないため、スクロール復元の警告を抑える
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  vi.resetAllMocks()
  useAuthStore.setState({ user: null })
  window.history.replaceState(null, '', '/')
})

describe('/free-busy/$token', () => {
  it('ストアにユーザーがいなくても、ログイン中の確認を経ずに空き時間を取得して表示する', async () => {
    vi.mocked(getFreeBusy).mockResolvedValueOnce({
      status: 200,
      data: {
        publisherDisplayName: '山田太郎',
        timezone: 'Asia/Tokyo',
        startMinute: 540,
        endMinute: 1080,
        days: [],
      },
      headers: new Headers(),
    })

    renderAt('/free-busy/tok_123')

    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: '山田太郎さんの空き時間',
      }),
    ).toBeInTheDocument()
    expect(getFreeBusy).toHaveBeenCalledWith('tok_123')
    expect(getMe).not.toHaveBeenCalled()
    expect(window.location.pathname).toBe('/free-busy/tok_123')
  })

  it('取得で401を返したら、閲覧画面を履歴に残さず redirect 付きでログイン画面へ遷移する', async () => {
    vi.mocked(getFreeBusy).mockResolvedValueOnce(unauthorized)
    const historyLength = window.history.length

    renderAt('/free-busy/tok_123')

    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect(new URLSearchParams(window.location.search).get('redirect')).toBe(
      '/free-busy/tok_123',
    )
    // 履歴に残すと、戻るで閲覧画面に戻ってまた401でログイン画面へ送られるため
    expect(window.history.length).toBe(historyLength)
  })

  it('トークンにクエリを壊す文字があっても、redirect にトークンをそのまま入れる', async () => {
    vi.mocked(getFreeBusy).mockResolvedValueOnce(unauthorized)

    renderAt('/free-busy/a%26b%3Fc')

    await waitFor(() => {
      expect(window.location.pathname).toBe('/login')
    })
    expect([...new URLSearchParams(window.location.search).keys()]).toEqual([
      'redirect',
    ])
    expect(new URLSearchParams(window.location.search).get('redirect')).toBe(
      '/free-busy/a%26b%3Fc',
    )
  })

  it('URLの / を含むトークンを、1つのパスセグメントのまま閲覧APIに渡す', async () => {
    vi.mocked(getFreeBusy).mockResolvedValueOnce({
      status: 404,
      data: { code: 'NOT_FOUND', message: 'not found' },
      headers: new Headers(),
    })

    renderAt('/free-busy/..%2Ffree-busy-links')

    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: 'このリンクは無効です',
      }),
    ).toBeInTheDocument()
    expect(getFreeBusy).toHaveBeenCalledWith('..%2Ffree-busy-links')
  })
})
