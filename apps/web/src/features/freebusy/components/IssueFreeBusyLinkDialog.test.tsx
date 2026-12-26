import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FreeBusyLinkWithToken } from '../../../api/generated'
import { issueFreeBusyLink } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import IssueFreeBusyLinkDialog from './IssueFreeBusyLinkDialog'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    issueFreeBusyLink: vi.fn(),
  }
})

vi.mock('../format', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../format')>()
  return {
    ...actual,
    getDeviceTimeZone: vi.fn().mockReturnValue('Asia/Tokyo'),
  }
})

function response(status: number, data?: unknown) {
  return { status, data, headers: new Headers() } as never
}

function linkWithToken(
  overrides?: Partial<FreeBusyLinkWithToken>,
): FreeBusyLinkWithToken {
  return {
    id: '00000000-0000-4000-8000-000000000001',
    url: '/free-busy/abc123',
    recipientNote: '',
    startDate: '2027-01-11',
    endDate: '2027-01-17',
    weekdays: [1, 2, 3, 4, 5],
    startMinute: 540,
    endMinute: 1080,
    timezone: 'Asia/Tokyo',
    expiresAt: '2027-01-18T00:00:00Z',
    createdAt: '2027-01-04T10:00:00Z',
    ...overrides,
  }
}

// A fixed "now" so initial form values are deterministic.
// 2027-01-04 is Monday → next week Mon = 2027-01-11
const NOW = new Date('2027-01-04T10:00:00Z')

function wrapper({ children }: { children: ReactNode }) {
  const queryClient = new QueryClient()
  return (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

interface RenderProps {
  open?: boolean
  onCancel?: () => void
  onIssuedClose?: (link: FreeBusyLinkWithToken) => void
  onUnauthorized?: () => void
}

function renderDialog(props: RenderProps = {}) {
  vi.stubEnv('TZ', 'UTC')
  const onCancel = props.onCancel ?? vi.fn()
  const onIssuedClose = props.onIssuedClose ?? vi.fn()
  const onUnauthorized = props.onUnauthorized ?? vi.fn()
  render(
    <IssueFreeBusyLinkDialog
      open={props.open ?? true}
      onCancel={onCancel}
      onIssuedClose={onIssuedClose}
      onUnauthorized={onUnauthorized}
      now={() => NOW}
    />,
    { wrapper },
  )
  return { onCancel, onIssuedClose, onUnauthorized }
}

beforeEach(() => {
  useAuthStore.setState({ user: { id: 'u1' } as never })
  vi.stubEnv('TZ', 'UTC')
})

afterEach(() => {
  useAuthStore.setState({ user: null })
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  vi.useRealTimers()
})

describe('IssueFreeBusyLinkDialog', () => {
  it('ダイアログが開いてタイトルと初期値が表示される', async () => {
    renderDialog()

    expect(
      screen.getByRole('heading', { name: '空き時間のリンクを発行' }),
    ).toBeInTheDocument()
    // start date is in the form
    expect(screen.getByDisplayValue('2027-01-11')).toBeInTheDocument()
    expect(screen.getByDisplayValue('2027-01-17')).toBeInTheDocument()
  })

  it('時間帯の選択欄に初期値を H:mm で表示する', () => {
    renderDialog()

    expect(
      screen.getByRole('combobox', { name: '開始時刻' }),
    ).toHaveTextContent('9:00')
    expect(
      screen.getByRole('combobox', { name: '終了時刻' }),
    ).toHaveTextContent('18:00')
  })

  it('open=false のときはダイアログが表示されない', () => {
    renderDialog({ open: false })
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('入力中に「キャンセル」を押すと onCancel が呼ばれる', async () => {
    const { onCancel } = renderDialog()

    fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))

    expect(onCancel).toHaveBeenCalled()
    expect(onCancel).toHaveBeenCalledTimes(1)
  })

  it('画面の判定でエラーがある場合は発行ボタンを押しても API を呼ばない', async () => {
    renderDialog()

    // Set a note that is too long (51 characters) to trigger noteTooLong error
    fireEvent.change(screen.getByRole('textbox', { name: '宛先メモ' }), {
      target: { value: 'a'.repeat(51) },
    })

    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => {
      expect(
        screen.getByText('宛先メモは50文字以内で入力してください。'),
      ).toBeInTheDocument()
    })
    expect(issueFreeBusyLink).not.toHaveBeenCalled()
  })

  it('期間・曜日・時間帯のエラーを、その入力欄の説明として読み上げる', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { code: 'PERIOD_TOO_LONG', field: 'endDate', message: '' },
          { code: 'NO_WEEKDAY_SELECTED', field: 'weekdays', message: '' },
          { code: 'INVALID_TIME_WINDOW', field: 'startMinute', message: '' },
        ],
      }),
    )

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    const period = '期間は60日以内で指定してください。'
    await waitFor(() =>
      expect(screen.getByLabelText('開始日')).toHaveAccessibleDescription(
        period,
      ),
    )
    expect(screen.getByLabelText('終了日')).toHaveAccessibleDescription(period)
    const timeWindow = '終了時刻は開始時刻より後を指定してください。'
    expect(
      screen.getByRole('combobox', { name: '開始時刻' }),
    ).toHaveAccessibleDescription(timeWindow)
    expect(
      screen.getByRole('combobox', { name: '終了時刻' }),
    ).toHaveAccessibleDescription(timeWindow)
    const weekdays = screen.getByRole('group', { name: '曜日' })
    expect(weekdays).toHaveAccessibleDescription(
      '曜日を1つ以上選んでください。',
    )
    expect(weekdays).not.toHaveAttribute('aria-invalid')
  })

  it('400 with details → 入力欄にエラーを表示する', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { code: 'NOTE_TOO_LONG', field: 'recipientNote', message: '' },
        ],
      }),
    )

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => {
      expect(
        screen.getByText('宛先メモは50文字以内で入力してください。'),
      ).toBeInTheDocument()
    })
  })

  it('400 with INVALID_TIMEZONE → 共通メッセージを表示する', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ code: 'INVALID_TIMEZONE', field: 'timezone', message: '' }],
      }),
    )

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => {
      expect(
        screen.getByText(
          'リンクを発行できませんでした。入力内容と端末の日時を確認して、再度お試しください。',
        ),
      ).toBeInTheDocument()
    })
  })

  it('500 → サーバーエラーの共通メッセージを表示する', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(500, {}))

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => {
      expect(
        screen.getByText(
          'リンクを発行できませんでした。時間をおいて再度お試しください。',
        ),
      ).toBeInTheDocument()
    })
    // Input values remain
    expect(screen.getByDisplayValue('2027-01-11')).toBeInTheDocument()
  })

  it('401 → ユーザーを消して onUnauthorized を呼ぶ', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(401, {}))
    const { onUnauthorized } = renderDialog()

    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('201 → 結果表示に切り替わり URL が表示される', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    vi.stubGlobal('location', { origin: 'https://example.com' })

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() => {
      expect(
        screen.getByRole('heading', { name: '空き時間のリンクを発行しました' }),
      ).toBeInTheDocument()
    })
    expect(
      screen.getByDisplayValue('https://example.com/free-busy/abc123'),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'このURLは今だけ表示されます。閉じた後は確認できません。',
      ),
    ).toBeInTheDocument()
    // 入力フォームは非表示
    expect(screen.queryByRole('button', { name: 'キャンセル' })).toBeNull()
    expect(screen.queryByRole('button', { name: '発行' })).toBeNull()
  })

  it('結果表示中の「閉じる」で onIssuedClose が link を引数に呼ばれる', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    const { onIssuedClose } = renderDialog()

    fireEvent.click(screen.getByRole('button', { name: '発行' }))
    await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })

    fireEvent.click(screen.getByRole('button', { name: '閉じる' }))

    expect(onIssuedClose).toHaveBeenCalledWith(link)
  })

  it('結果表示中に Escape で閉じても onIssuedClose が呼ばれる', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    const { onIssuedClose, onCancel } = renderDialog()

    fireEvent.click(screen.getByRole('button', { name: '発行' }))
    const heading = await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })

    fireEvent.keyDown(heading, { key: 'Escape' })

    await waitFor(() => expect(onIssuedClose).toHaveBeenCalledWith(link))
    expect(onCancel).not.toHaveBeenCalled()
  })

  it('入力中に Escape で閉じると onCancel だけが呼ばれる', async () => {
    const { onIssuedClose, onCancel } = renderDialog()

    fireEvent.keyDown(screen.getByRole('textbox', { name: '宛先メモ' }), {
      key: 'Escape',
    })

    await waitFor(() => expect(onCancel).toHaveBeenCalled())
    expect(onIssuedClose).not.toHaveBeenCalled()
  })

  it('発行中は「キャンセル」ボタンが無効になる', async () => {
    vi.mocked(issueFreeBusyLink).mockReturnValueOnce(
      new Promise(() => {}) as never,
    )

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'キャンセル' })).toBeDisabled(),
    )
    expect(screen.getByRole('button', { name: '発行' })).toBeDisabled()
  })

  it('コピー成功で2秒間「コピーしました」と表示される', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    vi.stubGlobal('location', { origin: 'https://example.com' })
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
    })

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))

    // Navigate to result with real timers
    await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })

    // Switch to fake timers for timer-dependent assertions
    vi.useFakeTimers()

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'コピー' }))
      // Allow clipboard.writeText Promise to resolve
      await Promise.resolve()
    })

    expect(
      screen.getByRole('button', { name: 'コピーしました' }),
    ).toBeInTheDocument()

    act(() => {
      vi.advanceTimersByTime(2000)
    })

    expect(screen.getByRole('button', { name: 'コピー' })).toBeInTheDocument()
  })

  it('コピー失敗でエラーメッセージを表示する', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    vi.stubGlobal('location', { origin: 'https://example.com' })
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
      configurable: true,
    })

    renderDialog()
    fireEvent.click(screen.getByRole('button', { name: '発行' }))
    await screen.findByRole('heading', {
      name: '空き時間のリンクを発行しました',
    })

    fireEvent.click(screen.getByRole('button', { name: 'コピー' }))

    await waitFor(() => {
      expect(
        screen.getByText(
          'コピーできませんでした。URLを選択してコピーしてください。',
        ),
      ).toBeInTheDocument()
    })
  })

  it('有効期限の変更前は終了日に追従し、変更後は追従しない。開き直すと追従に戻る', async () => {
    const { rerender } = render(
      <IssueFreeBusyLinkDialog
        open={true}
        onCancel={vi.fn()}
        onIssuedClose={vi.fn()}
        onUnauthorized={vi.fn()}
        now={() => NOW}
      />,
      { wrapper },
    )

    // Check initial expiresAt value
    expect(screen.getByDisplayValue('2027-01-18T00:00')).toBeInTheDocument()

    // Change endDate → expiresAt should follow
    await act(async () => {
      fireEvent.change(screen.getByDisplayValue('2027-01-17'), {
        target: { value: '2027-01-24' },
      })
    })

    await waitFor(() =>
      expect(screen.getByDisplayValue('2027-01-25T00:00')).toBeInTheDocument(),
    )

    // Edit expiresAt manually → should stop following
    await act(async () => {
      fireEvent.change(screen.getByDisplayValue('2027-01-25T00:00'), {
        target: { value: '2027-01-20T12:00' },
      })
    })
    await act(async () => {
      fireEvent.change(screen.getByDisplayValue('2027-01-24'), {
        target: { value: '2027-01-31' },
      })
    })
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.getByDisplayValue('2027-01-20T12:00')).toBeInTheDocument()

    // Reopen → should follow again
    rerender(
      <IssueFreeBusyLinkDialog
        open={false}
        onCancel={vi.fn()}
        onIssuedClose={vi.fn()}
        onUnauthorized={vi.fn()}
        now={() => NOW}
      />,
    )
    rerender(
      <IssueFreeBusyLinkDialog
        open={true}
        onCancel={vi.fn()}
        onIssuedClose={vi.fn()}
        onUnauthorized={vi.fn()}
        now={() => NOW}
      />,
    )
    await waitFor(() =>
      expect(screen.getByDisplayValue('2027-01-18T00:00')).toBeInTheDocument(),
    )
    await act(async () => {
      fireEvent.change(screen.getByDisplayValue('2027-01-17'), {
        target: { value: '2027-01-24' },
      })
    })
    await waitFor(() =>
      expect(screen.getByDisplayValue('2027-01-25T00:00')).toBeInTheDocument(),
    )
  })
})
