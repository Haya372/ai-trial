import {
  focusManager,
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query'
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  FreeBusyLinkSummary,
  FreeBusyLinkWithToken,
} from '../../../api/generated'
import {
  deleteFreeBusyLink,
  issueFreeBusyLink,
  listFreeBusyLinks,
} from '../../../api/generated'
import { freeBusyLinksKeys } from '../../../lib/queryKeys'
import { useAuthStore } from '../../../stores/auth'
import FreeBusyLinksPage from './FreeBusyLinksPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    listFreeBusyLinks: vi.fn(),
    deleteFreeBusyLink: vi.fn(),
    issueFreeBusyLink: vi.fn(),
  }
})

const toastSuccess = vi.hoisted(() => vi.fn())
vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), { error: vi.fn(), success: toastSuccess }),
  }
})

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

const FETCH_ERROR = '空き時間のリンクを取得できませんでした。'
const EMPTY = '発行中の空き時間のリンクはありません。'
const REVOKE_ERROR =
  'リンクを無効にできませんでした。時間をおいて再度お試しください。'

function link(overrides: Partial<FreeBusyLinkSummary>): FreeBusyLinkSummary {
  return {
    id: '00000000-0000-4000-8000-000000000001',
    recipientNote: '田中さん',
    startDate: '2027-01-04',
    endDate: '2027-01-10',
    weekdays: [1, 2, 3, 4, 5],
    startMinute: 540,
    endMinute: 1080,
    timezone: 'UTC',
    expiresAt: '2027-01-11T00:00:00Z',
    createdAt: '2026-12-25T01:30:00Z',
    ...overrides,
  }
}

const tanaka = link({})
const suzuki = link({
  id: '00000000-0000-4000-8000-000000000002',
  recipientNote: '鈴木さん',
})

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage() {
  const onUnauthorized = vi.fn()
  const queryClient = new QueryClient()
  render(<FreeBusyLinksPage onUnauthorized={onUnauthorized} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
  return { onUnauthorized, queryClient }
}

async function renderLoadedPage(links: FreeBusyLinkSummary[]) {
  vi.mocked(listFreeBusyLinks).mockResolvedValueOnce(response(200, { links }))
  const result = renderPage()
  await screen.findByRole('list')
  return result
}

function row(name: string) {
  const item = screen
    .getAllByRole('listitem')
    .find((el) => within(el).queryByText(name))
  if (!item) throw new Error(`row ${name} not found`)
  return within(item)
}

async function openRevokeDialog(name: string) {
  fireEvent.click(row(name).getByRole('button', { name: /無効にする/ }))
  return within(await screen.findByRole('alertdialog'))
}

beforeEach(() => {
  useAuthStore.setState({ user: { id: 'u1' } as never })
})

afterEach(() => {
  useAuthStore.setState({ user: null })
  vi.clearAllMocks()
  vi.unstubAllGlobals()
  focusManager.setFocused(undefined)
  onlineManager.setOnline(true)
})

function linkWithToken(
  overrides?: Partial<FreeBusyLinkWithToken>,
): FreeBusyLinkWithToken {
  return {
    id: '00000000-0000-4000-8000-000000000099',
    url: '/free-busy/tok',
    recipientNote: '山田さん',
    startDate: '2027-01-04',
    endDate: '2027-01-10',
    weekdays: [1, 2, 3, 4, 5],
    startMinute: 540,
    endMinute: 1080,
    timezone: 'UTC',
    expiresAt: '2027-01-11T00:00:00Z',
    createdAt: '2027-01-01T00:00:00Z',
    ...overrides,
  }
}

describe('FreeBusyLinksPage', () => {
  it('「カレンダーへ戻る」リンク・見出し・「リンクを発行」ボタン・一覧を表示する', async () => {
    await renderLoadedPage([tanaka])

    expect(
      screen.getByRole('link', { name: 'カレンダーへ戻る' }),
    ).toHaveAttribute('href', '/')
    expect(
      screen.getByRole('heading', { level: 1, name: '空き時間の共有' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'リンクを発行' }),
    ).toBeInTheDocument()
  })

  it('各行に宛先メモ・期間・曜日と時間帯・有効期限・発行日時を表示する', async () => {
    await renderLoadedPage([tanaka])

    const r = row('田中さん')
    expect(r.getByText('2027年1月4日〜2027年1月10日')).toBeInTheDocument()
    expect(r.getByText(/月・火・水・木・金 9:00〜18:00/)).toBeInTheDocument()
    expect(r.getByText('2027年1月11日 0:00まで')).toBeInTheDocument()
    expect(r.getByText('2026年12月25日 1:30に発行')).toBeInTheDocument()
  })

  it('同じ宛先メモのリンクでも「無効にする」ボタンを期間で区別できる', async () => {
    await renderLoadedPage([
      tanaka,
      {
        ...suzuki,
        recipientNote: '田中さん',
        startDate: '2027-01-11',
        endDate: '2027-01-17',
      },
      {
        ...tanaka,
        id: '00000000-0000-4000-8000-000000000003',
        recipientNote: '',
      },
    ])

    expect(
      screen
        .getAllByRole('button', { name: /無効にする/ })
        .map((button) => button.getAttribute('aria-label')),
    ).toEqual([
      '田中さん（2027年1月4日〜2027年1月10日）のリンクを無効にする',
      '田中さん（2027年1月11日〜2027年1月17日）のリンクを無効にする',
      '2027年1月4日〜2027年1月10日のリンクを無効にする',
    ])
  })

  it('サーバーが返した順に行を並べる', async () => {
    await renderLoadedPage([suzuki, tanaka])

    const items = screen.getAllByRole('listitem')
    expect(within(items[0]).getByText('鈴木さん')).toBeInTheDocument()
    expect(within(items[1]).getByText('田中さん')).toBeInTheDocument()
  })

  it('解釈できないタイムゾーンの行だけに注記を表示し、ほかの行も無効にできる', async () => {
    vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(204))
    await renderLoadedPage([tanaka, { ...suzuki, timezone: 'Foo/Bar' }])

    expect(
      row('鈴木さん').getByText(
        '（Foo/Barを解釈できないため、有効期限と発行日時は端末のタイムゾーンで表示しています）',
      ),
    ).toBeInTheDocument()
    expect(row('田中さん').queryByText(/解釈できないため/)).toBeNull()

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

    await waitFor(() => expect(screen.queryByText('田中さん')).toBeNull())
  })

  it('表示した後に期限が切れたリンクを残すため、ウィンドウのフォーカス・再接続では取り直さない', async () => {
    await renderLoadedPage([tanaka])

    act(() => {
      focusManager.setFocused(false)
      focusManager.setFocused(true)
      onlineManager.setOnline(false)
      onlineManager.setOnline(true)
    })

    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(listFreeBusyLinks).toHaveBeenCalledTimes(1)
  })

  it('取得中はローディングを表示する', () => {
    vi.mocked(listFreeBusyLinks).mockReturnValueOnce(new Promise(() => {}))
    renderPage()

    expect(screen.getByText('読み込み中...')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'リンクを発行' }),
    ).toBeInTheDocument()
  })

  it('有効なリンクが0件なら空の文言を表示する', async () => {
    vi.mocked(listFreeBusyLinks).mockResolvedValueOnce(
      response(200, { links: [] }),
    )
    renderPage()

    expect(await screen.findByText(EMPTY)).toBeInTheDocument()
  })

  it('取得に失敗したらエラーと「再読み込み」を表示し、「再読み込み」で取得し直す', async () => {
    vi.mocked(listFreeBusyLinks)
      .mockResolvedValueOnce(response(500))
      .mockResolvedValueOnce(response(200, { links: [tanaka] }))
    renderPage()

    expect(await screen.findByText(FETCH_ERROR)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'リンクを発行' }),
    ).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('田中さん')).toBeInTheDocument()
    expect(screen.queryByText(FETCH_ERROR)).toBeNull()
  })

  it('通信エラーでもエラーと「再読み込み」を表示する', async () => {
    vi.mocked(listFreeBusyLinks).mockRejectedValueOnce(new TypeError('fetch'))
    renderPage()

    expect(await screen.findByText(FETCH_ERROR)).toBeInTheDocument()
  })

  it('一覧の取得が401ならユーザーを消して onUnauthorized を呼ぶ', async () => {
    vi.mocked(listFreeBusyLinks).mockResolvedValueOnce(response(401))
    const { onUnauthorized } = renderPage()

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
    expect(screen.queryByText(FETCH_ERROR)).toBeNull()
  })

  it('「無効にする」で確認ダイアログを開き、「キャンセル」で閉じる', async () => {
    await renderLoadedPage([tanaka])

    const dialog = await openRevokeDialog('田中さん')
    expect(
      dialog.getByRole('heading', { name: 'このリンクを無効にしますか？' }),
    ).toBeInTheDocument()
    expect(
      dialog.getByText(
        '無効にすると、このリンクを開いても空き時間が表示されなくなります。元に戻せません。',
      ),
    ).toBeInTheDocument()

    fireEvent.click(dialog.getByRole('button', { name: 'キャンセル' }))

    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(deleteFreeBusyLink).not.toHaveBeenCalled()
    expect(screen.getByText('田中さん')).toBeInTheDocument()
  })

  it.each([204, 404])(
    '無効化APIが %i を返したら、行を取り除きトーストを表示してダイアログを閉じる',
    async (status) => {
      vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(status))
      await renderLoadedPage([suzuki, tanaka])

      const dialog = await openRevokeDialog('田中さん')
      fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

      await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
      expect(deleteFreeBusyLink).toHaveBeenCalledWith(tanaka.id)
      expect(screen.queryByText('田中さん')).toBeNull()
      expect(screen.getByText('鈴木さん')).toBeInTheDocument()
      expect(toastSuccess).toHaveBeenCalledWith('リンクを無効にしました')
      expect(listFreeBusyLinks).toHaveBeenCalledTimes(1)
    },
  )

  it('無効化の前に始まった一覧の取得が後から返っても、無効にした行を戻さない', async () => {
    vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(204))
    vi.mocked(listFreeBusyLinks).mockResolvedValueOnce(
      response(200, { links: [tanaka] }),
    )
    const { queryClient } = renderPage()
    await screen.findByText('田中さん')
    let resolveStaleList: (value: unknown) => void = () => {}
    vi.mocked(listFreeBusyLinks).mockReturnValueOnce(
      new Promise((resolve) => {
        resolveStaleList = resolve
      }) as never,
    )
    void queryClient.refetchQueries({ queryKey: freeBusyLinksKeys.list })

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    await act(async () => {
      resolveStaleList(response(200, { links: [tanaka] }))
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(screen.queryByText('田中さん')).toBeNull()
  })

  it('最後の1件を無効にしたら空の文言を表示する', async () => {
    vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(204))
    await renderLoadedPage([tanaka])

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

    expect(await screen.findByText(EMPTY)).toBeInTheDocument()
  })

  it.each([
    ['500', () => Promise.resolve(response(500))],
    ['通信エラー', () => Promise.reject(new TypeError('fetch'))],
  ])(
    '無効化が %s で失敗したら、ダイアログ内にエラーを表示して開いたままにする',
    async (_, result) => {
      vi.mocked(deleteFreeBusyLink).mockImplementationOnce(result)
      await renderLoadedPage([tanaka])

      const dialog = await openRevokeDialog('田中さん')
      fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

      expect(await dialog.findByText(REVOKE_ERROR)).toBeInTheDocument()
      expect(screen.getByRole('alertdialog')).toBeInTheDocument()
      // モーダルが開いている間は一覧が role の検索から外れるため、テキストで探す
      expect(screen.getByText('田中さん')).toBeInTheDocument()
      expect(toastSuccess).not.toHaveBeenCalled()
    },
  )

  it('無効化に失敗した後、キャンセルして開き直すとエラーを消す', async () => {
    vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(500))
    await renderLoadedPage([tanaka])

    let dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))
    await dialog.findByText(REVOKE_ERROR)
    fireEvent.click(dialog.getByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())

    dialog = await openRevokeDialog('田中さん')
    expect(dialog.queryByText(REVOKE_ERROR)).toBeNull()
  })

  it('無効化に失敗した後、再送信を始めたらエラーを消す', async () => {
    vi.mocked(deleteFreeBusyLink)
      .mockResolvedValueOnce(response(500))
      .mockReturnValueOnce(new Promise(() => {}))
    await renderLoadedPage([tanaka])

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))
    await dialog.findByText(REVOKE_ERROR)
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

    await waitFor(() => expect(dialog.queryByText(REVOKE_ERROR)).toBeNull())
  })

  it('無効化の送信中は「キャンセル」できない', async () => {
    vi.mocked(deleteFreeBusyLink).mockReturnValueOnce(new Promise(() => {}))
    await renderLoadedPage([tanaka])

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

    await waitFor(() =>
      expect(dialog.getByRole('button', { name: 'キャンセル' })).toBeDisabled(),
    )
  })

  it('無効化APIが401ならユーザーを消して onUnauthorized を呼ぶ', async () => {
    vi.mocked(deleteFreeBusyLink).mockResolvedValueOnce(response(401))
    const { onUnauthorized } = await renderLoadedPage([tanaka])

    const dialog = await openRevokeDialog('田中さん')
    fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('「リンクを発行」ボタンを押すと発行ダイアログが開く', async () => {
    await renderLoadedPage([tanaka])

    fireEvent.click(screen.getByRole('button', { name: 'リンクを発行' }))

    await screen.findByRole('heading', { name: '空き時間のリンクを発行' })
  })

  it('発行完了でリストの先頭に新しいリンクを追加してダイアログを閉じる', async () => {
    const issued = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, issued))
    vi.stubGlobal('location', { origin: 'https://example.com' })

    await renderLoadedPage([tanaka])

    fireEvent.click(screen.getByRole('button', { name: 'リンクを発行' }))
    await screen.findByRole('heading', { name: '空き時間のリンクを発行' })

    // Submit the form with default values
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    // Issued result screen appears
    await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })

    // Close → dialog closes and new link appears at top of the list
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))

    await waitFor(() => {
      expect(
        screen.queryByRole('heading', {
          name: '空き時間のリンクを発行しました',
        }),
      ).not.toBeInTheDocument()
    })

    const items = screen.getAllByRole('listitem')
    expect(within(items[0]).getByText('山田さん')).toBeInTheDocument()
    expect(within(items[1]).getByText('田中さん')).toBeInTheDocument()
  })

  async function issueAndClose() {
    fireEvent.click(screen.getByRole('button', { name: 'リンクを発行' }))
    await screen.findByRole('heading', { name: '空き時間のリンクを発行' })
    fireEvent.click(screen.getByRole('button', { name: '発行' }))
    await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })
    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))
    await waitFor(() =>
      expect(
        screen.queryByRole('heading', {
          name: '空き時間のリンクを発行しました',
        }),
      ).toBeNull(),
    )
  }

  it('一覧の取得に失敗していたら、発行して閉じてもエラーと「再読み込み」を残す', async () => {
    vi.mocked(listFreeBusyLinks).mockResolvedValueOnce(response(500))
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(201, linkWithToken()),
    )
    vi.stubGlobal('location', { origin: 'https://example.com' })
    renderPage()
    await screen.findByText(FETCH_ERROR)

    await issueAndClose()

    expect(screen.getByText(FETCH_ERROR)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: '再読み込み' }),
    ).toBeInTheDocument()
    expect(screen.queryByText('山田さん')).toBeNull()
  })

  it('閉じる前に始まった一覧の取得が後から返っても、発行したリンクを消さない', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(201, linkWithToken()),
    )
    vi.stubGlobal('location', { origin: 'https://example.com' })
    const { queryClient } = await renderLoadedPage([tanaka])
    let resolveStaleList: (value: unknown) => void = () => {}
    vi.mocked(listFreeBusyLinks).mockReturnValueOnce(
      new Promise((resolve) => {
        resolveStaleList = resolve
      }) as never,
    )
    void queryClient.refetchQueries({ queryKey: freeBusyLinksKeys.list })

    await issueAndClose()
    await act(async () => {
      resolveStaleList(response(200, { links: [tanaka] }))
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(screen.getByText('山田さん')).toBeInTheDocument()
  })
})
