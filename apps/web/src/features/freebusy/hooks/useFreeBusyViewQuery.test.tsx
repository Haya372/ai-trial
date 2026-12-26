import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { FreeBusyViewResponse } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { useFreeBusyViewQuery } from './useFreeBusyViewQuery'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, getFreeBusy: vi.fn() }
})

function createWrapper() {
  const queryClient = new QueryClient()
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

const mockUser = {
  id: 'user-1',
  email: 'test@example.com',
  displayName: 'Test User',
}

const view: FreeBusyViewResponse = {
  publisherDisplayName: '山田太郎',
  timezone: 'Asia/Tokyo',
  startMinute: 540,
  endMinute: 1080,
  days: [],
}

async function mockResponse(status: number, data: unknown) {
  const { getFreeBusy } = await import('../../../api/generated')
  vi.mocked(getFreeBusy).mockResolvedValueOnce({
    data,
    status,
    headers: new Headers(),
  } as never)
  return getFreeBusy
}

beforeEach(() => {
  vi.clearAllMocks()
  useAuthStore.setState({ user: mockUser })
})

afterEach(() => {
  useAuthStore.setState({ user: null })
})

describe('useFreeBusyViewQuery', () => {
  it('200 のときトークンで取得した空き時間を返す', async () => {
    const getFreeBusy = await mockResponse(200, view)

    const { result } = renderHook(() => useFreeBusyViewQuery('tok_123'), {
      wrapper: createWrapper(),
    })

    await waitFor(() => expect(result.current.isSuccess).toBe(true))
    expect(result.current.data).toEqual(view)
    expect(getFreeBusy).toHaveBeenCalledWith('tok_123')
  })

  it('トークンをエンコードして渡し、/・?・# を含むトークンで別のAPIのURLを取得しない', async () => {
    const getFreeBusy = await mockResponse(404, {
      code: 'NOT_FOUND',
      message: 'not found',
    })

    const { result } = renderHook(
      () => useFreeBusyViewQuery('../free-busy-links?a#b'),
      { wrapper: createWrapper() },
    )

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(getFreeBusy).toHaveBeenCalledWith('..%2Ffree-busy-links%3Fa%23b')
  })

  it('401 のとき unauthorized になり、ストアのユーザーを消す', async () => {
    await mockResponse(401, { code: 'UNAUTHORIZED', message: 'unauthorized' })

    const { result } = renderHook(() => useFreeBusyViewQuery('tok_123'), {
      wrapper: createWrapper(),
    })

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(result.current.error).toEqual({ kind: 'unauthorized' })
    expect(useAuthStore.getState().user).toBeNull()
  })

  it.each([
    [404, 'NOT_FOUND'],
    [410, 'GONE'],
  ])(
    '%i のとき invalid になり、ストアのユーザーは残す',
    async (status, code) => {
      await mockResponse(status, { code, message: 'invalid' })

      const { result } = renderHook(() => useFreeBusyViewQuery('tok_123'), {
        wrapper: createWrapper(),
      })

      await waitFor(() => expect(result.current.isError).toBe(true))
      expect(result.current.error).toEqual({ kind: 'invalid' })
      expect(useAuthStore.getState().user).toEqual(mockUser)
    },
  )

  it('500 のとき unknown になる', async () => {
    await mockResponse(500, { code: 'INTERNAL_ERROR', message: 'error' })

    const { result } = renderHook(() => useFreeBusyViewQuery('tok_123'), {
      wrapper: createWrapper(),
    })

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(result.current.error).toEqual({ kind: 'unknown' })
  })

  it('通信に失敗したとき unknown になる', async () => {
    const { getFreeBusy } = await import('../../../api/generated')
    vi.mocked(getFreeBusy).mockRejectedValueOnce(new TypeError('fetch failed'))

    const { result } = renderHook(() => useFreeBusyViewQuery('tok_123'), {
      wrapper: createWrapper(),
    })

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(result.current.error).toEqual({ kind: 'unknown' })
  })
})
