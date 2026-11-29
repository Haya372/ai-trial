import { QueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { describe, expect, it, vi } from 'vitest'
import { eventsKeys } from '../../lib/queryKeys'
import { runEventMutation } from './runEventMutation'

const t = i18next.getFixedT('ja', 'event')

const { mockToastError, mockToastSuccess } = vi.hoisted(() => ({
  mockToastError: vi.fn(),
  mockToastSuccess: vi.fn(),
}))

vi.mock('@repo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@repo/ui')>()
  return {
    ...actual,
    toast: Object.assign(vi.fn(), {
      error: mockToastError,
      success: mockToastSuccess,
    }),
  }
})

function createQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

describe('runEventMutation', () => {
  it('期待するstatusが返った場合、クエリを無効化し成功トーストを表示してonSuccessを呼ぶ', async () => {
    const queryClient = createQueryClient()
    const invalidateSpy = vi.spyOn(queryClient, 'invalidateQueries')
    const onSuccess = vi.fn()

    await runEventMutation({
      queryClient,
      request: Promise.resolve({ status: 204, data: undefined }),
      expectedStatus: 204,
      mode: 'delete',
      successMessage: '予定を削除しました',
      t,
      onSuccess,
    })

    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: eventsKeys.all })
    expect(mockToastSuccess).toHaveBeenCalledWith('予定を削除しました')
    expect(onSuccess).toHaveBeenCalled()
  })

  it('成功時、レスポンスのdataをonSuccessに渡す', async () => {
    const queryClient = createQueryClient()
    const onSuccess = vi.fn()
    const createdEvent = { id: 'event-1', title: '新しい予定' }

    await runEventMutation({
      queryClient,
      request: Promise.resolve({ status: 201, data: createdEvent }),
      expectedStatus: 201,
      mode: 'create',
      successMessage: '予定を登録しました',
      t,
      onSuccess,
    })

    expect(onSuccess).toHaveBeenCalledWith(createdEvent)
  })

  it('期待しないstatusが返った場合、エラートーストを表示しonSuccessを呼ばない', async () => {
    const queryClient = createQueryClient()
    const onSuccess = vi.fn()

    await runEventMutation({
      queryClient,
      request: Promise.resolve({
        status: 500,
        data: { code: 'INTERNAL_ERROR' },
      }),
      expectedStatus: 204,
      mode: 'delete',
      successMessage: '予定を削除しました',
      t,
      onSuccess,
    })

    expect(mockToastError).toHaveBeenCalledWith(
      'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    )
    expect(onSuccess).not.toHaveBeenCalled()
  })

  it('期待しないstatusでhandleErrorがtrueを返した場合、エラートーストを表示しない', async () => {
    mockToastError.mockClear()
    const queryClient = createQueryClient()
    const onSuccess = vi.fn()
    const handleError = vi.fn().mockReturnValue(true)
    const errorData = { code: 'VALIDATION_ERROR' }

    await runEventMutation({
      queryClient,
      request: Promise.resolve({ status: 400, data: errorData }),
      expectedStatus: 201,
      mode: 'create',
      successMessage: '予定を登録しました',
      t,
      onSuccess,
      handleError,
    })

    expect(handleError).toHaveBeenCalledWith(errorData)
    expect(mockToastError).not.toHaveBeenCalled()
    expect(onSuccess).not.toHaveBeenCalled()
  })

  it('期待しないstatusでhandleErrorがfalseを返した場合、エラートーストを表示する', async () => {
    mockToastError.mockClear()
    const queryClient = createQueryClient()

    await runEventMutation({
      queryClient,
      request: Promise.resolve({
        status: 500,
        data: { code: 'INTERNAL_ERROR' },
      }),
      expectedStatus: 201,
      mode: 'create',
      successMessage: '予定を登録しました',
      t,
      onSuccess: vi.fn(),
      handleError: () => false,
    })

    expect(mockToastError).toHaveBeenCalledWith(
      'サーバーエラーが発生しました。しばらく経ってから再試行してください',
    )
  })

  it('requestが例外を投げた場合、エラートーストを表示しonSuccessを呼ばない', async () => {
    const queryClient = createQueryClient()
    const onSuccess = vi.fn()

    await runEventMutation({
      queryClient,
      request: Promise.reject(new Error('network error')),
      expectedStatus: 204,
      mode: 'delete',
      successMessage: '予定を削除しました',
      t,
      onSuccess,
    })

    expect(mockToastError).toHaveBeenCalledWith('予定の削除に失敗しました')
    expect(onSuccess).not.toHaveBeenCalled()
  })

  it('requestが例外を投げてhandleErrorがtrueを返した場合、エラートーストを表示しない', async () => {
    mockToastError.mockClear()
    const queryClient = createQueryClient()
    const handleError = vi.fn().mockReturnValue(true)
    const error = new Error('network error')

    await runEventMutation({
      queryClient,
      request: Promise.reject(error),
      expectedStatus: 204,
      mode: 'delete',
      successMessage: '予定を削除しました',
      t,
      onSuccess: vi.fn(),
      handleError,
    })

    expect(handleError).toHaveBeenCalledWith(error)
    expect(mockToastError).not.toHaveBeenCalled()
  })

  it('requestが例外を投げてhandleErrorがfalseを返した場合、エラートーストを表示する', async () => {
    mockToastError.mockClear()
    const queryClient = createQueryClient()

    await runEventMutation({
      queryClient,
      request: Promise.reject(new Error('network error')),
      expectedStatus: 204,
      mode: 'delete',
      successMessage: '予定を削除しました',
      t,
      onSuccess: vi.fn(),
      handleError: () => false,
    })

    expect(mockToastError).toHaveBeenCalledWith('予定の削除に失敗しました')
  })
})
