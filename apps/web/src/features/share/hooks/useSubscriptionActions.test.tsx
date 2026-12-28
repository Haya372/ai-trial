import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useSubscriptionActions } from './useSubscriptionActions'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    subscribeToShare: vi.fn(),
    deleteSubscription: vi.fn(),
  }
})

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), { error: vi.fn(), success: vi.fn() }),
  }
})

const rawToken = '../../events?a#b'
const encodedToken = '..%2F..%2Fevents%3Fa%23b'

async function mockSubscribed() {
  const { subscribeToShare, deleteSubscription } = await import(
    '../../../api/generated'
  )
  vi.mocked(subscribeToShare).mockResolvedValueOnce({
    data: { id: 'sub-1' },
    status: 201,
    headers: new Headers(),
  } as never)
  vi.mocked(deleteSubscription).mockResolvedValueOnce({
    data: undefined,
    status: 204,
    headers: new Headers(),
  } as never)
  return subscribeToShare
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('useSubscriptionActions', () => {
  it('追加のとき、/・?・# を含むトークンをエンコードして渡す', async () => {
    const subscribeToShare = await mockSubscribed()
    const { result } = renderHook(() => useSubscriptionActions(rawToken, false))

    await act(() => result.current.onSubscribe())

    expect(subscribeToShare).toHaveBeenCalledWith(encodedToken)
  })

  it('追加済みから削除するときの購読IDの取得でも、トークンをエンコードして渡す', async () => {
    const subscribeToShare = await mockSubscribed()
    const { result } = renderHook(() => useSubscriptionActions(rawToken, true))

    await act(() => result.current.onUnsubscribe())

    expect(subscribeToShare).toHaveBeenCalledWith(encodedToken)
  })
})
