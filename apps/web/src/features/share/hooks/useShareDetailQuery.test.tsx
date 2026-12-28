import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useShareDetailQuery } from './useShareDetailQuery'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, getShareByToken: vi.fn() }
})

function createWrapper() {
  const queryClient = new QueryClient()
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

async function mockNotFound() {
  const { getShareByToken } = await import('../../../api/generated')
  vi.mocked(getShareByToken).mockResolvedValueOnce({
    data: { code: 'NOT_FOUND', message: 'not found' },
    status: 404,
    headers: new Headers(),
  } as never)
  return getShareByToken
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('useShareDetailQuery', () => {
  it('トークンをそのまま1つのパスセグメントとして渡す', async () => {
    const getShareByToken = await mockNotFound()

    const { result } = renderHook(() => useShareDetailQuery('tok_123'), {
      wrapper: createWrapper(),
    })

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(getShareByToken).toHaveBeenCalledWith('tok_123')
  })

  it('トークンをエンコードして渡し、/・?・# を含むトークンで別のAPIのURLを取得しない', async () => {
    const getShareByToken = await mockNotFound()

    const { result } = renderHook(
      () => useShareDetailQuery('../../events?a#b'),
      { wrapper: createWrapper() },
    )

    await waitFor(() => expect(result.current.isError).toBe(true))
    expect(getShareByToken).toHaveBeenCalledWith('..%2F..%2Fevents%3Fa%23b')
  })
})
