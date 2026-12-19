import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { createElement } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { withdrawAccount } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { useWithdrawAccount } from './useWithdrawAccount'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, withdrawAccount: vi.fn() }
})

const { mockToastSuccess } = vi.hoisted(() => ({
  mockToastSuccess: vi.fn(),
}))
vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      success: mockToastSuccess,
      error: vi.fn(),
    }),
  }
})

function response(status: number, data: unknown = null) {
  return { status, data, headers: new Headers() } as never
}

function wrapper({ children }: { children: ReactNode }) {
  return createElement(
    QueryClientProvider,
    { client: new QueryClient() },
    children,
  )
}

function renderHookWithCallbacks() {
  const callbacks = {
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
    onWithdrawn: vi.fn(),
  }
  const result = renderHook(() => useWithdrawAccount(callbacks), { wrapper })
  return { ...callbacks, ...result }
}

beforeEach(() => {
  useAuthStore.getState().setUser({
    id: '00000000-0000-4000-8000-000000000001',
    email: 'alice@example.com',
    displayName: 'Alice',
  })
})

afterEach(() => {
  vi.clearAllMocks()
  useAuthStore.setState({ user: null })
})

describe('useWithdrawAccount', () => {
  it('204のとき、clearUserしてトーストを表示してonWithdrawnを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(response(204))
    const { result, onWithdrawn } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onWithdrawn).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
    expect(mockToastSuccess).toHaveBeenCalledWith('退会しました')
    expect(result.current.failed).toBe(false)
  })

  it('通信失敗のとき、failed=trueにする', async () => {
    vi.mocked(withdrawAccount).mockRejectedValueOnce(new Error('network'))
    const { result, onWithdrawn } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(onWithdrawn).not.toHaveBeenCalled()
  })

  it('401のとき、clearUserしてonUnauthorizedを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(401, { code: 'UNAUTHORIZED', message: '' }),
    )
    const { result, onUnauthorized } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(useAuthStore.getState().user).toBeNull()
    expect(result.current.failed).toBe(false)
  })

  it('403 REAUTH_REQUIREDのとき、onReauthRequiredを呼ぶ', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { result, onReauthRequired } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
    expect(result.current.failed).toBe(false)
  })

  it('500のとき、onAccountStaleを呼んでfailed=trueにする', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    const { result, onAccountStale, onWithdrawn } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(onAccountStale).toHaveBeenCalled()
    expect(onWithdrawn).not.toHaveBeenCalled()
  })

  it('送信開始時にfailed=falseにリセットする', async () => {
    vi.mocked(withdrawAccount)
      .mockRejectedValueOnce(new Error('first'))
      .mockResolvedValueOnce(response(204))
    const { result, onWithdrawn } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })
    await waitFor(() => expect(result.current.failed).toBe(true))

    act(() => {
      void result.current.submit()
    })
    await waitFor(() => expect(onWithdrawn).toHaveBeenCalled())
    expect(result.current.failed).toBe(false)
  })

  it('送信中はisSubmitting=trueになる', async () => {
    let resolve!: (v: never) => void
    const pending = new Promise<never>((r) => {
      resolve = r
    })
    vi.mocked(withdrawAccount).mockReturnValueOnce(pending)
    const { result } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.isSubmitting).toBe(true))
    resolve({ status: 204, data: null, headers: new Headers() } as never)
  })

  // 204・401 の後は /login へ遷移するので、遷移までのあいだにもう一度送信させない
  it.each([204, 401])(
    '%iのとき、遷移するまでisSubmitting=trueのままにする',
    async (status) => {
      vi.mocked(withdrawAccount).mockResolvedValueOnce(response(status))
      const { result, onWithdrawn, onUnauthorized } = renderHookWithCallbacks()

      act(() => {
        void result.current.submit()
      })

      await waitFor(() =>
        expect(
          status === 204 ? onWithdrawn : onUnauthorized,
        ).toHaveBeenCalled(),
      )
      expect(result.current.isSubmitting).toBe(true)
    },
  )

  it('通信失敗のとき、isSubmitting=falseに戻す', async () => {
    vi.mocked(withdrawAccount).mockRejectedValueOnce(new Error('network'))
    const { result } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(result.current.isSubmitting).toBe(false)
  })

  it('500のとき、isSubmitting=falseに戻す', async () => {
    vi.mocked(withdrawAccount).mockResolvedValueOnce(response(500))
    const { result } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(result.current.isSubmitting).toBe(false)
  })
})
