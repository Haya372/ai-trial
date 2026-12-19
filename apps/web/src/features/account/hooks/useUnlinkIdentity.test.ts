import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { createElement } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { unlinkIdentity } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { useUnlinkIdentity } from './useUnlinkIdentity'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, unlinkIdentity: vi.fn() }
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
    provider: 'mock',
    onClose: vi.fn(),
    onReauthRequired: vi.fn(),
    onAccountStale: vi.fn(),
    onUnauthorized: vi.fn(),
  }
  const result = renderHook(() => useUnlinkIdentity(callbacks), { wrapper })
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

describe('useUnlinkIdentity', () => {
  it('204のとき、トーストを表示してonCloseとonAccountStaleを呼ぶ', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(response(204))
    const { result, onClose, onAccountStale } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(mockToastSuccess).toHaveBeenCalledWith('IdP連携を解除しました')
    expect(onAccountStale).toHaveBeenCalled()
    expect(result.current.failed).toBe(false)
  })

  it('通信失敗のとき、failed=trueにしてダイアログを開いたまま保つ', async () => {
    vi.mocked(unlinkIdentity).mockRejectedValueOnce(new Error('network'))
    const { result, onClose } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(onClose).not.toHaveBeenCalled()
  })

  it('401のとき、clearUserしてonUnauthorizedを呼ぶ', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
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
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(403, { code: 'REAUTH_REQUIRED', message: '' }),
    )
    const { result, onReauthRequired } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onReauthRequired).toHaveBeenCalled())
    expect(result.current.failed).toBe(false)
  })

  it('409 PASSWORD_REQUIREDのとき、failed=trueにする', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(409, {
        code: 'CONFLICT',
        message: '',
        details: [{ field: '', code: 'PASSWORD_REQUIRED', message: '' }],
      }),
    )
    const { result, onClose, onAccountStale } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(onClose).not.toHaveBeenCalled()
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('500のとき、failed=trueにする', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce(
      response(500, { code: 'INTERNAL_ERROR', message: '' }),
    )
    const { result, onAccountStale } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(onAccountStale).toHaveBeenCalled()
  })

  it('送信開始時にfailed=falseにリセットする', async () => {
    vi.mocked(unlinkIdentity)
      .mockRejectedValueOnce(new Error('first'))
      .mockResolvedValueOnce(response(204))
    const { result, onClose } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })
    await waitFor(() => expect(result.current.failed).toBe(true))

    act(() => {
      void result.current.submit()
    })
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(result.current.failed).toBe(false)
  })

  it('送信中はisSubmitting=trueになる', async () => {
    let resolve!: (v: never) => void
    const pending = new Promise<never>((r) => {
      resolve = r
    })
    vi.mocked(unlinkIdentity).mockReturnValueOnce(pending)
    const { result } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.isSubmitting).toBe(true))
    resolve({ status: 204, data: null, headers: new Headers() } as never)
  })

  // 401 の後は /login へ遷移するので、遷移までのあいだにもう一度送信させない
  it('401のとき、遷移するまでisSubmitting=trueのままにする', async () => {
    vi.mocked(unlinkIdentity).mockResolvedValueOnce({
      status: 401,
      data: null,
      headers: new Headers(),
    } as never)
    const { result, onUnauthorized } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(onUnauthorized).toHaveBeenCalled())
    expect(result.current.isSubmitting).toBe(true)
  })

  it('通信失敗のとき、isSubmitting=falseに戻す', async () => {
    vi.mocked(unlinkIdentity).mockRejectedValueOnce(new Error('network'))
    const { result } = renderHookWithCallbacks()

    act(() => {
      void result.current.submit()
    })

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(result.current.isSubmitting).toBe(false)
  })
})
