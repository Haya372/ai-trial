import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FreeBusyLinkWithToken } from '../../../api/generated'
import { issueFreeBusyLink } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { useIssueFreeBusyLink } from './useIssueFreeBusyLink'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    issueFreeBusyLink: vi.fn(),
  }
})

// Mock getDeviceTimeZone to control its output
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

function wrapper({ children }: { children: ReactNode }) {
  const queryClient = new QueryClient()
  return (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

// Provide a fixed "now" so initial form values are deterministic.
// 2027-01-04 is Monday → next week Mon = 2027-01-11
const NOW = new Date('2027-01-04T10:00:00Z')

function renderIssueHook(open = true) {
  vi.stubEnv('TZ', 'UTC')
  const onUnauthorized = vi.fn()
  return {
    onUnauthorized,
    ...renderHook(
      () =>
        useIssueFreeBusyLink({
          open,
          onUnauthorized,
          now: () => NOW,
        }),
      { wrapper },
    ),
  }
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
})

describe('useIssueFreeBusyLink', () => {
  it('初期値が正しく設定されている (翌週の月〜日)', () => {
    const { result } = renderIssueHook()
    expect(result.current.form.getValues('startDate')).toBe('2027-01-11')
    expect(result.current.form.getValues('endDate')).toBe('2027-01-17')
    expect(result.current.form.getValues('weekdays')).toEqual([1, 2, 3, 4, 5])
    expect(result.current.form.getValues('expiresAt')).toBe('2027-01-18T00:00')
    expect(result.current.issued).toBeNull()
    expect(result.current.formError).toBeNull()
    expect(result.current.fieldErrors).toEqual({})
  })

  it('open が false → true になったとき初期値を再生成し前回の状態を破棄する', async () => {
    const { result, rerender } = renderHook(
      ({ open }: { open: boolean }) =>
        useIssueFreeBusyLink({ open, onUnauthorized: vi.fn(), now: () => NOW }),
      { wrapper, initialProps: { open: false } },
    )

    // Transition to open
    rerender({ open: true })

    expect(result.current.form.getValues('startDate')).toBe('2027-01-11')
    expect(result.current.formError).toBeNull()
  })

  it('有効期限を編集する前は終了日の変更に追従する', async () => {
    const { result } = renderIssueHook()

    act(() => {
      result.current.form.setValue('endDate', '2027-01-24')
    })

    // Allow the effect to run
    await waitFor(() => {
      expect(result.current.form.getValues('expiresAt')).toBe(
        '2027-01-25T00:00',
      )
    })
  })

  it('有効期限を編集した後は終了日の変更に追従しない', async () => {
    const { result } = renderIssueHook()

    act(() => {
      result.current.onExpiresAtEdited()
      result.current.form.setValue('endDate', '2027-01-24')
    })

    await new Promise((r) => setTimeout(r, 50))
    // expiresAt should stay at the original value
    expect(result.current.form.getValues('expiresAt')).toBe('2027-01-18T00:00')
  })

  it('画面の判定でエラーがあれば API を呼ばない', async () => {
    const { result } = renderIssueHook()

    // Clear weekdays to trigger noWeekday error
    act(() => {
      result.current.form.setValue('weekdays', [])
    })

    await act(async () => {
      await result.current.onSubmit()
    })

    expect(issueFreeBusyLink).not.toHaveBeenCalled()
    expect(result.current.fieldErrors.weekdays).toBe('noWeekday')
  })

  it('タイムゾーンが取れないとき API を呼ばず timezoneUnavailable', async () => {
    const { getDeviceTimeZone } = await import('../format')
    vi.mocked(getDeviceTimeZone).mockReturnValueOnce(undefined)

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    expect(issueFreeBusyLink).not.toHaveBeenCalled()
    expect(result.current.formError).toBe('timezoneUnavailable')
  })

  it('201 → issued に link と fullUrl が入る', async () => {
    const link = linkWithToken()
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(201, link))
    vi.stubGlobal('location', { origin: 'https://example.com' })

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.issued).not.toBeNull()
    })
    expect(result.current.issued?.link).toEqual(link)
    expect(result.current.issued?.fullUrl).toBe(
      'https://example.com/free-busy/abc123',
    )
    expect(result.current.formError).toBeNull()
  })

  it('400 with details → 入力欄に対応する details を fieldErrors に', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { code: 'NOTE_TOO_LONG', field: 'recipientNote', message: '' },
        ],
      }),
    )

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.fieldErrors.recipientNote).toBe('noteTooLong')
    })
    expect(result.current.formError).toBeNull()
    expect(result.current.issued).toBeNull()
  })

  it('400 with INVALID_TIMEZONE → fieldErrors なし・formError = validation', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [{ code: 'INVALID_TIMEZONE', field: 'timezone', message: '' }],
      }),
    )

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.formError).toBe('validation')
    })
    expect(result.current.fieldErrors).toEqual({})
  })

  it.each([
    ['空', { details: [] }],
    ['フィールドなし', {}],
  ])('400 で details が%s → formError = validation', async (_, body) => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, { code: 'VALIDATION_ERROR', message: '', ...body }),
    )

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.formError).toBe('validation')
    })
  })

  it('400 with 入力欄に対応する details と INVALID_TIMEZONE の混在 → fieldErrors と formError の両方', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(
      response(400, {
        code: 'VALIDATION_ERROR',
        message: '',
        details: [
          { code: 'NOTE_TOO_LONG', field: 'recipientNote', message: '' },
          { code: 'INVALID_TIMEZONE', field: 'timezone', message: '' },
        ],
      }),
    )

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.fieldErrors.recipientNote).toBe('noteTooLong')
    })
    expect(result.current.formError).toBe('validation')
  })

  it('413 → formError = validation', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(413, {}))

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.formError).toBe('validation')
    })
  })

  it('500 → formError = server', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(500, {}))

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.formError).toBe('server')
    })
  })

  it('ネットワークエラー → formError = server', async () => {
    vi.mocked(issueFreeBusyLink).mockRejectedValueOnce(new TypeError('fetch'))

    const { result } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.formError).toBe('server')
    })
  })

  it('401 → ユーザーを消して onUnauthorized を呼ぶ', async () => {
    vi.mocked(issueFreeBusyLink).mockResolvedValueOnce(response(401, {}))

    const { result, onUnauthorized } = renderIssueHook()

    await act(async () => {
      await result.current.onSubmit()
    })

    await waitFor(() => {
      expect(onUnauthorized).toHaveBeenCalled()
    })
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('発行中は isSubmitting = true', async () => {
    let resolve: (v: unknown) => void = () => {}
    vi.mocked(issueFreeBusyLink).mockReturnValueOnce(
      new Promise((r) => {
        resolve = r
      }) as never,
    )

    const { result } = renderIssueHook()

    act(() => {
      void result.current.onSubmit()
    })

    await waitFor(() => {
      expect(result.current.isSubmitting).toBe(true)
    })

    act(() => {
      resolve(response(201, linkWithToken()))
    })

    await waitFor(() => {
      expect(result.current.isSubmitting).toBe(false)
    })
  })
})
