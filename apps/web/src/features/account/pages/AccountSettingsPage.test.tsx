import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AccountResponse } from '../../../api/generated'
import { getAccount } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import AccountSettingsPage from './AccountSettingsPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, getAccount: vi.fn() }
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

const FETCH_ERROR = 'アカウント情報を取得できませんでした。'
const SECTION_TITLES = ['メールアドレス', 'パスワード', 'IdP連携', '退会']

const account: AccountResponse = {
  id: '00000000-0000-4000-8000-000000000001',
  email: 'alice@example.com',
  displayName: 'Alice',
  hasPassword: true,
  identities: [
    {
      provider: 'mock',
      linkedAt: '2026-11-30T15:30:00Z',
    },
  ],
}

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage(queryClient = new QueryClient()) {
  const onUnauthorized = vi.fn()
  const { unmount } = render(
    <AccountSettingsPage onUnauthorized={onUnauthorized} />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>
          {children}
        </QueryClientProvider>
      ),
    },
  )
  return { onUnauthorized, unmount }
}

async function renderLoadedPage(data: AccountResponse) {
  vi.mocked(getAccount).mockResolvedValueOnce(response(200, data))
  renderPage()
  await screen.findByRole('region', { name: 'メールアドレス' })
}

function section(name: string) {
  return within(screen.getByRole('region', { name }))
}

afterEach(() => {
  useAuthStore.setState({ user: null })
  vi.unstubAllEnvs()
})

describe('AccountSettingsPage', () => {
  it('見出しと「カレンダーへ戻る」リンクと4つのセクションを上から順に表示する', async () => {
    await renderLoadedPage(account)

    expect(
      screen.getByRole('heading', { level: 1, name: 'アカウント設定' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'カレンダーへ戻る' }),
    ).toHaveAttribute('href', '/')
    expect(
      screen
        .getAllByRole('region')
        .map((el) => within(el).getByRole('heading', { level: 2 }).textContent),
    ).toEqual(SECTION_TITLES)
  })

  it('「メールアドレス」セクションに登録メールアドレスと「変更」ボタンを表示する', async () => {
    await renderLoadedPage(account)

    const email = section('メールアドレス')
    expect(email.getByText('alice@example.com')).toBeInTheDocument()
    expect(email.getByRole('button', { name: '変更' })).toBeInTheDocument()
  })

  it('パスワードを持つ場合は「パスワードを変更」ボタンを表示する', async () => {
    await renderLoadedPage(account)

    const password = section('パスワード')
    expect(
      password.getByRole('button', { name: 'パスワードを変更' }),
    ).toBeInTheDocument()
    expect(
      password.queryByRole('button', { name: 'パスワードを設定' }),
    ).not.toBeInTheDocument()
    expect(
      password.queryByText(/パスワードが設定されていません。/),
    ).not.toBeInTheDocument()
  })

  it('パスワードを持たない場合は説明と「パスワードを設定」ボタンを表示する', async () => {
    await renderLoadedPage({ ...account, hasPassword: false })

    const password = section('パスワード')
    expect(
      password.getByText(
        'パスワードが設定されていません。設定すると、メールアドレスとパスワードでもログインできます。',
      ),
    ).toBeInTheDocument()
    expect(
      password.getByRole('button', { name: 'パスワードを設定' }),
    ).toBeInTheDocument()
    expect(
      password.queryByRole('button', { name: 'パスワードを変更' }),
    ).not.toBeInTheDocument()
  })

  it('IdP連携がある場合は表示名とブラウザのタイムゾーンでの連携日と「連携を解除」ボタンを表示する', async () => {
    // UTCとは日付がずれるTZにしないと、UTCで表示する誤った実装でも通ってしまう
    vi.stubEnv('TZ', 'Asia/Tokyo')
    await renderLoadedPage(account)

    const identity = section('IdP連携')
    expect(identity.getByText('mock IdP')).toBeInTheDocument()
    expect(identity.getByText('2026年12月1日に連携')).toBeInTheDocument()
    expect(
      identity.getByRole('button', { name: '連携を解除' }),
    ).toBeInTheDocument()
    expect(
      identity.queryByText('連携しているIdPアカウントはありません。'),
    ).not.toBeInTheDocument()
  })

  it('未知のIdPは識別子をそのまま表示する', async () => {
    await renderLoadedPage({
      ...account,
      identities: [
        { provider: 'other-idp', linkedAt: account.identities[0].linkedAt },
      ],
    })

    expect(section('IdP連携').getByText('other-idp')).toBeInTheDocument()
  })

  it('IdP連携がない場合は「連携しているIdPアカウントはありません。」を表示する', async () => {
    await renderLoadedPage({ ...account, identities: [] })

    const identity = section('IdP連携')
    expect(
      identity.getByText('連携しているIdPアカウントはありません。'),
    ).toBeInTheDocument()
    expect(
      identity.queryByRole('button', { name: '連携を解除' }),
    ).not.toBeInTheDocument()
  })

  it('「退会」セクションに説明と「退会する」ボタンを表示する', async () => {
    await renderLoadedPage(account)

    const withdrawal = section('退会')
    expect(
      withdrawal.getByText(
        '退会すると、予定・タグ・共有リンクがすべて削除されます。',
      ),
    ).toBeInTheDocument()
    expect(
      withdrawal.getByRole('button', { name: '退会する' }),
    ).toBeInTheDocument()
  })

  it.each([
    [
      '500を返した',
      () => vi.mocked(getAccount).mockResolvedValueOnce(response(500)),
    ],
    [
      '通信に失敗した',
      () =>
        vi
          .mocked(getAccount)
          .mockRejectedValueOnce(new TypeError('Failed to fetch')),
    ],
  ])(
    '取得で%s場合はエラーと「再読み込み」ボタンを表示し、セクションは表示しない',
    async (_, arrange) => {
      arrange()
      renderPage()

      expect(await screen.findByRole('alert')).toHaveTextContent(FETCH_ERROR)
      expect(
        screen.getByRole('heading', { level: 1, name: 'アカウント設定' }),
      ).toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: '再読み込み' }),
      ).toBeInTheDocument()
      expect(screen.queryAllByRole('region')).toHaveLength(0)
    },
  )

  it('取得中は「読み込み中」を表示し、セクションとエラーは表示しない', () => {
    vi.mocked(getAccount).mockReturnValueOnce(new Promise(() => {}))
    renderPage()

    expect(screen.getByText('読み込み中')).toBeInTheDocument()
    expect(screen.queryAllByRole('region')).toHaveLength(0)
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
  })

  it('「再読み込み」で取得し直している間は、エラーと「再読み込み」ボタンの代わりに「読み込み中」を表示する', async () => {
    vi.mocked(getAccount)
      .mockResolvedValueOnce(response(500))
      .mockReturnValueOnce(new Promise(() => {}))
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent(FETCH_ERROR)

    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(await screen.findByText('読み込み中')).toBeInTheDocument()
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: '再読み込み' }),
    ).not.toBeInTheDocument()
  })

  it('「再読み込み」で取得し直し、成功したらセクションを表示する', async () => {
    vi.mocked(getAccount)
      .mockResolvedValueOnce(response(500))
      .mockResolvedValueOnce(response(200, account))
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent(FETCH_ERROR)

    fireEvent.click(screen.getByRole('button', { name: '再読み込み' }))

    expect(
      await screen.findByRole('region', { name: 'メールアドレス' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(getAccount).toHaveBeenCalledTimes(2)
  })

  it('開き直したときの取得に失敗したら、前回取得したセクションを表示せずエラーを表示する', async () => {
    const queryClient = new QueryClient()
    vi.mocked(getAccount)
      .mockResolvedValueOnce(response(200, account))
      .mockResolvedValueOnce(response(500))
    const first = renderPage(queryClient)
    await screen.findByRole('region', { name: 'メールアドレス' })
    first.unmount()
    // 画面を離れてから開き直すまでの間に、キャッシュの破棄（タイマー）が走る
    await new Promise((resolve) => setTimeout(resolve, 0))

    renderPage(queryClient)

    expect(await screen.findByRole('alert')).toHaveTextContent(FETCH_ERROR)
    expect(screen.queryByText('alice@example.com')).not.toBeInTheDocument()
    expect(screen.queryAllByRole('region')).toHaveLength(0)
  })

  it('401を返したらストアのユーザーを破棄し、onUnauthorized を呼ぶ', async () => {
    useAuthStore.setState({
      user: { id: account.id, email: account.email, displayName: 'Alice' },
    })
    vi.mocked(getAccount).mockResolvedValueOnce(response(401))
    const { onUnauthorized } = renderPage()

    await waitFor(() => {
      expect(onUnauthorized).toHaveBeenCalledTimes(1)
    })
    expect(useAuthStore.getState().user).toBeNull()
    expect(screen.queryByText(FETCH_ERROR)).not.toBeInTheDocument()
  })
})
