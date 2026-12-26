import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import type { ComponentProps, ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AccountResponse } from '../../../api/generated'
import {
  createSSOAuthorization,
  disableTwoFactorAuthentication,
  getAccount,
  reauthenticateWithPassword,
} from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import type { OperationDialogsProps } from '../components/OperationDialogs'
import AccountSettingsPage from './AccountSettingsPage'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    getAccount: vi.fn(),
    reauthenticateWithPassword: vi.fn(),
    createSSOAuthorization: vi.fn(),
    disableTwoFactorAuthentication: vi.fn(),
  }
})

// 操作ごとのダイアログの中身はこのテストの対象外のため、受け取ったpropsだけを記録する
const operationDialogs = vi.hoisted(() => ({
  props: null as OperationDialogsProps | null,
}))
vi.mock('../components/OperationDialogs', () => ({
  default: (props: OperationDialogsProps) => {
    operationDialogs.props = props
    return null
  },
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

const FETCH_ERROR = 'アカウント情報を取得できませんでした。'
const SECTION_TITLES = [
  'メールアドレス',
  'パスワード',
  '2要素認証',
  'IdP連携',
  '退会',
]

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
  twoFactor: { enabled: false },
  sessionIssuedVia: 'password',
}

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function renderPage(
  queryClient = new QueryClient(),
  props: Partial<ComponentProps<typeof AccountSettingsPage>> = {},
) {
  const onUnauthorized = vi.fn()
  const { unmount } = render(
    <AccountSettingsPage onUnauthorized={onUnauthorized} {...props} />,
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
  vi.clearAllMocks()
  operationDialogs.props = null
})

describe('AccountSettingsPage', () => {
  it('見出しと「カレンダーへ戻る」リンクと5つのセクションを上から順に表示する', async () => {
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

  it('「2要素認証」セクションにアカウントの2要素認証の状態を表示する', async () => {
    await renderLoadedPage({
      ...account,
      twoFactor: {
        enabled: true,
        enabledAt: '2026-11-30T03:00:00Z',
        recoveryCodeRemaining: 9,
      },
    })

    expect(
      section('2要素認証').getByText('未使用のリカバリーコード: 9個'),
    ).toBeInTheDocument()
  })

  it('「退会」セクションに説明と「退会する」ボタンを表示する', async () => {
    await renderLoadedPage(account)

    const withdrawal = section('退会')
    expect(
      withdrawal.getByText(
        '退会すると、予定・タグ・共有リンク・空き時間のリンクがすべて削除されます。',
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

describe('AccountSettingsPage（本人確認）', () => {
  const REAUTH_TITLE = '本人確認'
  const EXPIRED =
    '本人確認の有効期限が切れました。もう一度本人確認をしてください。'
  const future = () => new Date(Date.now() + 5 * 60 * 1000).toISOString()
  const past = () => new Date(Date.now() - 1000).toISOString()

  function reauthDialog() {
    return screen.queryByRole('dialog')
  }

  async function renderWith(
    data: AccountResponse,
    props: Partial<ComponentProps<typeof AccountSettingsPage>> = {},
  ) {
    vi.mocked(getAccount).mockResolvedValue(response(200, data))
    const result = renderPage(new QueryClient(), props)
    await screen.findByRole('region', { name: 'メールアドレス' })
    return result
  }

  it.each([
    ['メールアドレス', '変更', 'emailChange'],
    ['IdP連携', '連携を解除', 'unlinkIdentity'],
    ['退会', '退会する', 'withdrawal'],
    ['2要素認証', '2要素認証を有効にする', 'twoFactorEnable'],
  ])(
    '「%s」の「%s」を押すと、本人確認をしていなければ本人確認ダイアログを開く',
    async (sectionName, buttonName) => {
      await renderWith(account)
      fireEvent.click(
        section(sectionName).getByRole('button', { name: buttonName }),
      )
      expect(
        await screen.findByRole('heading', { name: REAUTH_TITLE }),
      ).toBeInTheDocument()
      expect(operationDialogs.props?.operation).toBeNull()
    },
  )

  it('「パスワードを設定」を押すと、本人確認をしていなければ本人確認ダイアログを開く', async () => {
    await renderWith({ ...account, hasPassword: false })
    fireEvent.click(
      section('パスワード').getByRole('button', { name: 'パスワードを設定' }),
    )
    expect(
      await screen.findByRole('heading', { name: REAUTH_TITLE }),
    ).toBeInTheDocument()
  })

  it('本人確認が有効期限切れなら、本人確認ダイアログを開く', async () => {
    await renderWith({ ...account, reauthenticatedUntil: past() })
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    expect(
      await screen.findByRole('heading', { name: REAUTH_TITLE }),
    ).toBeInTheDocument()
  })

  it('本人確認が有効期限内なら、本人確認ダイアログを開かずに操作のダイアログへ進む', async () => {
    await renderWith({ ...account, reauthenticatedUntil: future() })
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('withdrawal'),
    )
    expect(reauthDialog()).not.toBeInTheDocument()
  })

  it('本人確認が有効期限内なら、「2要素認証を有効にする」で本人確認ダイアログを開かずに有効化ダイアログへ進む', async () => {
    await renderWith({ ...account, reauthenticatedUntil: future() })
    fireEvent.click(
      section('2要素認証').getByRole('button', {
        name: '2要素認証を有効にする',
      }),
    )
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('twoFactorEnable'),
    )
    expect(reauthDialog()).not.toBeInTheDocument()
  })

  it('本人確認に成功したら、本人確認ダイアログを閉じて操作のダイアログへ進み、アカウント情報を取得し直す', async () => {
    vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(response(204))
    await renderWith(account)
    fireEvent.click(
      section('メールアドレス').getByRole('button', { name: '変更' }),
    )
    fireEvent.change(
      await screen.findByLabelText('パスワード', { selector: 'input' }),
      {
        target: { value: 'secret-pass' },
      },
    )
    fireEvent.click(screen.getByRole('button', { name: '確認' }))
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('emailChange'),
    )
    await waitFor(() => expect(reauthDialog()).not.toBeInTheDocument())
    expect(getAccount).toHaveBeenCalledTimes(2)
  })

  it('「キャンセル」で本人確認ダイアログを閉じ、操作のダイアログへは進まない', async () => {
    await renderWith(account)
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))
    await waitFor(() => expect(reauthDialog()).not.toBeInTheDocument())
    expect(operationDialogs.props?.operation).toBeNull()
  })

  it('PASSWORD_NOT_SETなら、アカウント情報を取得し直してIdPの表示に切り替える', async () => {
    vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'PASSWORD_NOT_SET', message: '' }],
      }),
    )
    await renderWith(account)
    vi.mocked(getAccount).mockResolvedValue(
      response(200, { ...account, hasPassword: false }),
    )
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    fireEvent.change(
      await screen.findByLabelText('パスワード', { selector: 'input' }),
      {
        target: { value: 'secret-pass' },
      },
    )
    fireEvent.click(screen.getByRole('button', { name: '確認' }))
    expect(
      await screen.findByRole('button', { name: 'IdPで本人確認' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByLabelText('パスワード', { selector: 'input' }),
    ).not.toBeInTheDocument()
  })

  it('PASSWORD_SETなら、アカウント情報を取得し直してパスワードの表示に切り替える', async () => {
    vi.mocked(createSSOAuthorization).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'PASSWORD_SET', message: '' }],
      }),
    )
    await renderWith({ ...account, hasPassword: false })
    vi.mocked(getAccount).mockResolvedValue(response(200, account))
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'IdPで本人確認' }),
    )
    expect(
      await screen.findByLabelText('パスワード', { selector: 'input' }),
    ).toBeInTheDocument()
  })

  it('本人確認の送信で401なら、onUnauthorizedを呼ぶ', async () => {
    vi.mocked(reauthenticateWithPassword).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { onUnauthorized } = await renderWith(account)
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    fireEvent.change(
      await screen.findByLabelText('パスワード', { selector: 'input' }),
      {
        target: { value: 'secret-pass' },
      },
    )
    fireEvent.click(screen.getByRole('button', { name: '確認' }))
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
  })

  it('操作のダイアログからREAUTH_REQUIREDを受けたら、操作のダイアログを閉じて期限切れの表示で本人確認ダイアログを開く', async () => {
    await renderWith({ ...account, reauthenticatedUntil: future() })
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('withdrawal'),
    )
    act(() => operationDialogs.props?.onReauthRequired('withdrawal'))
    expect(await screen.findByText(EXPIRED)).toBeInTheDocument()
    expect(operationDialogs.props?.operation).toBeNull()
  })

  it('「パスワードを変更」を押すと、本人確認をしていなくても本人確認ダイアログを開かずに「パスワードを変更」ダイアログを開く', async () => {
    await renderWith(account)
    fireEvent.click(
      section('パスワード').getByRole('button', { name: 'パスワードを変更' }),
    )
    expect(
      await screen.findByRole('heading', { name: 'パスワードを変更' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('heading', { name: REAUTH_TITLE }),
    ).not.toBeInTheDocument()
  })

  it('「パスワードを変更」ダイアログの「キャンセル」で閉じる', async () => {
    await renderWith(account)
    fireEvent.click(
      section('パスワード').getByRole('button', { name: 'パスワードを変更' }),
    )
    fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))
    await waitFor(() =>
      expect(
        screen.queryByRole('heading', { name: 'パスワードを変更' }),
      ).not.toBeInTheDocument(),
    )
  })

  describe('2要素認証が有効なとき', () => {
    const DISABLE_TITLE = '2要素認証を無効にしますか？'
    const REISSUE_TITLE = 'リカバリーコードを再発行'
    const CODE_LABEL = '認証アプリのコード、またはリカバリーコード'
    const enabledAccount: AccountResponse = {
      ...account,
      twoFactor: {
        enabled: true,
        enabledAt: '2026-11-30T03:00:00Z',
        recoveryCodeRemaining: 9,
      },
    }

    function clickInTwoFactor(name: string) {
      fireEvent.click(section('2要素認証').getByRole('button', { name }))
    }

    it('「2要素認証を無効にする」を押すと、本人確認をしていなくても本人確認ダイアログを開かずに無効化ダイアログを開く', async () => {
      await renderWith(enabledAccount)
      clickInTwoFactor('2要素認証を無効にする')

      expect(
        await screen.findByRole('heading', { name: DISABLE_TITLE }),
      ).toBeInTheDocument()
      expect(screen.getByLabelText(CODE_LABEL)).toBeInTheDocument()
      expect(
        screen.queryByRole('heading', { name: REAUTH_TITLE }),
      ).not.toBeInTheDocument()
    })

    it('SSOで発行したセッションなら、無効化ダイアログにコードの入力欄を表示しない', async () => {
      await renderWith({ ...enabledAccount, sessionIssuedVia: 'sso' })
      clickInTwoFactor('2要素認証を無効にする')

      await screen.findByRole('heading', { name: DISABLE_TITLE })
      expect(screen.queryByLabelText(CODE_LABEL)).not.toBeInTheDocument()
    })

    it('「リカバリーコードを再発行」を押すと、本人確認をしていなくても本人確認ダイアログを開かずに再発行ダイアログを開く', async () => {
      await renderWith(enabledAccount)
      clickInTwoFactor('リカバリーコードを再発行')

      expect(
        await screen.findByRole('heading', { name: REISSUE_TITLE }),
      ).toBeInTheDocument()
      expect(
        screen.queryByRole('heading', { name: REAUTH_TITLE }),
      ).not.toBeInTheDocument()
    })

    it.each([
      ['2要素認証を無効にする', DISABLE_TITLE],
      ['リカバリーコードを再発行', REISSUE_TITLE],
    ])('「%s」のダイアログの「キャンセル」で閉じる', async (button, title) => {
      await renderWith(enabledAccount)
      clickInTwoFactor(button)
      fireEvent.click(await screen.findByRole('button', { name: 'キャンセル' }))

      await waitFor(() =>
        expect(
          screen.queryByRole('heading', { name: title }),
        ).not.toBeInTheDocument(),
      )
    })

    it('無効にしたら、ダイアログを閉じ、取得し直したアカウント情報でセクションを無効の表示に切り替える', async () => {
      await renderWith(enabledAccount)
      vi.mocked(disableTwoFactorAuthentication).mockResolvedValueOnce(
        response(204),
      )
      vi.mocked(getAccount).mockResolvedValue(response(200, account))
      clickInTwoFactor('2要素認証を無効にする')
      // The page also has a region labelled パスワード, so look inside the dialog.
      const dialog = within(await screen.findByRole('dialog'))
      fireEvent.change(dialog.getByLabelText('パスワード'), {
        target: { value: 'Passw0rd!' },
      })
      fireEvent.change(dialog.getByLabelText(CODE_LABEL), {
        target: { value: '123456' },
      })
      fireEvent.click(dialog.getByRole('button', { name: '無効にする' }))

      // The open dialog hides the rest of the page from the accessibility
      // tree, so wait for it to close before looking at the section.
      await waitFor(() =>
        expect(
          screen.queryByRole('heading', { name: DISABLE_TITLE }),
        ).not.toBeInTheDocument(),
      )
      expect(
        await section('2要素認証').findByRole('button', {
          name: '2要素認証を有効にする',
        }),
      ).toBeInTheDocument()
    })
  })

  it('操作のダイアログがアカウント情報が古いと伝えたら、取得し直して表示を切り替える', async () => {
    await renderWith({
      ...account,
      hasPassword: false,
      reauthenticatedUntil: future(),
    })
    vi.mocked(getAccount).mockResolvedValue(response(200, account))
    act(() => operationDialogs.props?.onAccountStale())
    expect(
      await section('パスワード').findByRole('button', {
        name: 'パスワードを変更',
      }),
    ).toBeInTheDocument()
  })

  it('操作のダイアログが401を伝えたら、onUnauthorizedを呼ぶ', async () => {
    const { onUnauthorized } = await renderWith(account)
    act(() => operationDialogs.props?.onUnauthorized())
    expect(onUnauthorized).toHaveBeenCalled()
  })

  it('操作のダイアログを閉じたら、操作をなしに戻す', async () => {
    await renderWith({ ...account, reauthenticatedUntil: future() })
    fireEvent.click(section('退会').getByRole('button', { name: '退会する' }))
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('withdrawal'),
    )
    act(() => operationDialogs.props?.onClose())
    expect(operationDialogs.props?.operation).toBeNull()
  })

  it('IdPでの本人確認から戻ったときの操作があれば、操作のダイアログを開いた状態で表示する', async () => {
    await renderWith(
      { ...account, hasPassword: false },
      { initialOperation: 'passwordSetup' },
    )
    expect(operationDialogs.props?.operation).toBe('passwordSetup')
    expect(reauthDialog()).not.toBeInTheDocument()
  })

  it.each([
    ['expired', EXPIRED],
    [
      'identityMismatch',
      'ログイン中のアカウントに連携しているIdPアカウントで本人確認してください。',
    ],
    [
      'stale',
      'IdPでログインし直したことを確認できませんでした。もう一度お試しください。',
    ],
    [
      'passwordSet',
      'パスワードが設定されているため、パスワードで本人確認してください。',
    ],
    ['failed', '本人確認に失敗しました。もう一度お試しください。'],
  ] as const)(
    'IdPでの本人確認のエラー%sを見出しの下に表示する',
    async (reauthError, message) => {
      await renderWith(account, { initialReauthError: reauthError })
      expect(screen.getByRole('alert')).toHaveTextContent(message)
    },
  )

  it('アカウント情報の取得に失敗しても、IdPでの本人確認のエラーを表示する', async () => {
    vi.mocked(getAccount).mockResolvedValueOnce(response(500))
    renderPage(new QueryClient(), { initialReauthError: 'stale' })
    await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(2))
    expect(
      screen.getByText(
        'IdPでログインし直したことを確認できませんでした。もう一度お試しください。',
      ),
    ).toBeInTheDocument()
  })

  it('パスワードありで「連携を解除」→ 本人確認後に解除ダイアログへ進む際、unlinkProviderにproviderを渡す', async () => {
    await renderWith({ ...account, reauthenticatedUntil: future() })
    fireEvent.click(
      section('IdP連携').getByRole('button', { name: '連携を解除' }),
    )
    await waitFor(() =>
      expect(operationDialogs.props?.operation).toBe('unlinkIdentity'),
    )
    expect(operationDialogs.props?.unlinkProvider).toBe('mock')
  })

  it('パスワードなしで「連携を解除」→ 本人確認なしで「先にパスワードを設定してください」ダイアログを開く', async () => {
    await renderWith({ ...account, hasPassword: false })
    fireEvent.click(
      section('IdP連携').getByRole('button', { name: '連携を解除' }),
    )
    expect(
      await screen.findByRole('heading', {
        name: '先にパスワードを設定してください',
      }),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('heading', { name: REAUTH_TITLE }),
    ).not.toBeInTheDocument()
    expect(operationDialogs.props?.operation).toBeNull()
  })

  it('「先にパスワードを設定してください」ダイアログの「パスワードを設定」→ 本人確認へ進む', async () => {
    await renderWith({ ...account, hasPassword: false })
    fireEvent.click(
      section('IdP連携').getByRole('button', { name: '連携を解除' }),
    )
    await screen.findByRole('heading', {
      name: '先にパスワードを設定してください',
    })
    fireEvent.click(screen.getByRole('button', { name: 'パスワードを設定' }))
    expect(
      await screen.findByRole('heading', { name: REAUTH_TITLE }),
    ).toBeInTheDocument()
  })

  it('操作のダイアログのonWithdrawnにはonUnauthorizedと同じ動作をするコールバックを渡す', async () => {
    const { onUnauthorized } = await renderWith(account)
    act(() => operationDialogs.props?.onWithdrawn())
    expect(onUnauthorized).toHaveBeenCalled()
  })
})
