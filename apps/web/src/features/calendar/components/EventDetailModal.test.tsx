import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { EventResponse } from '../../../api/generated'
import EventDetailModal from './EventDetailModal'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return { ...actual, deleteEvent: vi.fn(), deleteSubscription: vi.fn() }
})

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

function createWrapper() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

const mockEvent: EventResponse = {
  id: 'event-1',
  title: 'デザインレビュー',
  description: null,
  startAt: new Date(2026, 8, 13, 10, 0).toISOString(), // 2026-09-13 10:00
  endAt: new Date(2026, 8, 13, 11, 0).toISOString(), // 2026-09-13 11:00
  location: null,
  url: null,
  isSubscribed: false,
  subscriptionId: null,
  tags: [],
  recurringSeries: null,
}

const mockEventWithDetails: EventResponse = {
  ...mockEvent,
  description: '設計方針をレビューする',
  location: '会議室A',
  url: 'https://example.com/agenda',
}

const mockSubscribedEvent: EventResponse = {
  ...mockEvent,
  isSubscribed: true,
  subscriptionId: 'subscription-1',
}

function renderModal(
  props: Partial<React.ComponentProps<typeof EventDetailModal>> = {},
) {
  const onClose = vi.fn()
  const onEdit = vi.fn()
  const onShare = vi.fn()
  render(
    <EventDetailModal
      open={true}
      event={mockEvent}
      onClose={onClose}
      onEdit={onEdit}
      onShare={onShare}
      {...props}
    />,
    { wrapper: createWrapper() },
  )
  return { onClose, onEdit, onShare }
}

describe('EventDetailModal', () => {
  describe('表示制御', () => {
    it('open が false のとき何も表示しない', () => {
      renderModal({ open: false })
      expect(screen.queryByText('デザインレビュー')).not.toBeInTheDocument()
    })

    it('open が true かつ event が渡されたとき予定タイトルを表示する', () => {
      renderModal()
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
    })

    it('open が true かつ event が null のとき何も表示しない', () => {
      renderModal({ event: null })
      // event が null の場合はモーダル内容を表示しない
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  describe('繰り返し設定の要約', () => {
    // 2026-12-07 (Mon) 10:00 in Asia/Tokyo
    const mockRecurringEvent: EventResponse = {
      ...mockEvent,
      startAt: '2026-12-07T01:00:00Z',
      endAt: '2026-12-07T02:00:00Z',
      recurringSeries: {
        id: 'series-1',
        pattern: { type: 'weekly' },
        end: { type: 'count', count: 10 },
        timezone: 'Asia/Tokyo',
      },
    }

    it('繰り返し予定のとき「繰り返し」に要約を表示する', () => {
      renderModal({ event: mockRecurringEvent })
      expect(screen.getByText(/^繰り返し:/)).toBeInTheDocument()
      expect(screen.getByText('毎週 月曜日・10回')).toBeInTheDocument()
    })

    it('単発の予定では「繰り返し」を表示しない', () => {
      renderModal()
      expect(screen.queryByText(/^繰り返し:/)).not.toBeInTheDocument()
    })

    it('共有リンクから追加した予定では「繰り返し」を表示しない', () => {
      renderModal({
        event: {
          ...mockRecurringEvent,
          isSubscribed: true,
          subscriptionId: 'subscription-1',
        },
      })
      expect(screen.queryByText(/^繰り返し:/)).not.toBeInTheDocument()
      expect(screen.queryByText('毎週 月曜日・10回')).not.toBeInTheDocument()
    })
  })

  describe('コンテンツ', () => {
    it('開始時刻・終了時刻を表示する', () => {
      renderModal()
      // 時刻が何らかの形で表示されること
      expect(screen.getByText(/10:00/)).toBeInTheDocument()
      expect(screen.getByText(/11:00/)).toBeInTheDocument()
    })

    it('メモ・場所・URLがある場合はそれぞれ表示する', () => {
      renderModal({ event: mockEventWithDetails })
      expect(screen.getByText('設計方針をレビューする')).toBeInTheDocument()
      expect(screen.getByText('会議室A')).toBeInTheDocument()
      expect(
        screen.getByRole('link', { name: 'https://example.com/agenda' }),
      ).toHaveAttribute('href', 'https://example.com/agenda')
    })

    it('メモ・場所・URLがnullの場合はそれぞれ表示しない', () => {
      renderModal()
      expect(screen.queryByText('メモ')).not.toBeInTheDocument()
      expect(screen.queryByText('場所')).not.toBeInTheDocument()
      expect(screen.queryByText('URL')).not.toBeInTheDocument()
    })

    it('タグを付与順に表示する', () => {
      renderModal({
        event: {
          ...mockEvent,
          tags: [
            { id: 'tag-2', name: '趣味', color: 'green' },
            { id: 'tag-1', name: '仕事', color: 'blue' },
          ],
        },
      })
      expect(screen.getByText('タグ:', { exact: false })).toBeInTheDocument()
      const badges = screen
        .getByRole('dialog')
        .querySelectorAll('[data-slot="tag-badge"]')
      expect([...badges].map((badge) => badge.textContent)).toEqual([
        '趣味',
        '仕事',
      ])
    })

    it('タグがない場合はタグ欄を表示しない', () => {
      renderModal()
      expect(
        screen.queryByText('タグ:', { exact: false }),
      ).not.toBeInTheDocument()
    })

    it('開始・終了ラベルをコロン区切りで表示する', () => {
      renderModal()
      expect(screen.getByText('開始:', { exact: false })).toBeInTheDocument()
      expect(screen.getByText('終了:', { exact: false })).toBeInTheDocument()
    })
  })

  describe('編集', () => {
    it('編集ボタン押下でonEditをイベント付きで呼ぶ', () => {
      const { onEdit } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: '編集' }))
      expect(onEdit).toHaveBeenCalledWith(mockEvent)
    })
  })

  describe('共有', () => {
    it('「共有リンクを生成」ボタンが表示される', () => {
      renderModal()
      expect(
        screen.getByRole('button', { name: '共有リンクを生成' }),
      ).toBeInTheDocument()
    })

    it('「共有リンクを生成」ボタン押下でonShareをイベント付きで呼ぶ', () => {
      const { onShare } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: '共有リンクを生成' }))
      expect(onShare).toHaveBeenCalledWith(mockEvent)
    })
  })

  describe('この日を表示', () => {
    it('onShowDay を渡さないとき「この日を表示」を表示しない', () => {
      renderModal()
      expect(
        screen.queryByRole('button', { name: 'この日を表示' }),
      ).not.toBeInTheDocument()
    })

    it('onShowDay を渡すと「この日を表示」を表示し、押下で onShowDay をイベント付きで呼ぶ', () => {
      const onShowDay = vi.fn()
      renderModal({ onShowDay })
      fireEvent.click(screen.getByRole('button', { name: 'この日を表示' }))
      expect(onShowDay).toHaveBeenCalledWith(mockEvent)
    })

    it('共有リンクから追加した予定でも onShowDay を渡すと「この日を表示」を表示し、押下で onShowDay を呼ぶ', () => {
      const onShowDay = vi.fn()
      renderModal({ event: mockSubscribedEvent, onShowDay })
      fireEvent.click(screen.getByRole('button', { name: 'この日を表示' }))
      expect(onShowDay).toHaveBeenCalledWith(mockSubscribedEvent)
    })
  })

  describe('購読中の予定（isSubscribed）', () => {
    it('isSubscribedがtrueのとき「閲覧専用」を表示する', () => {
      renderModal({ event: mockSubscribedEvent })
      expect(screen.getByText('閲覧専用')).toBeInTheDocument()
    })

    it('isSubscribedがfalseのとき「閲覧専用」を表示しない', () => {
      renderModal()
      expect(screen.queryByText('閲覧専用')).not.toBeInTheDocument()
    })

    it('isSubscribedがtrueのとき編集・共有ボタンを表示しない', () => {
      renderModal({ event: mockSubscribedEvent })
      expect(
        screen.queryByRole('button', { name: '編集' }),
      ).not.toBeInTheDocument()
      expect(
        screen.queryByRole('button', { name: '共有リンクを生成' }),
      ).not.toBeInTheDocument()
    })

    it('isSubscribedがtrueのとき「カレンダーから削除」ボタンを表示する', () => {
      renderModal({ event: mockSubscribedEvent })
      expect(
        screen.getByRole('button', { name: 'カレンダーから削除' }),
      ).toBeInTheDocument()
    })

    it('isSubscribedがfalseのとき「カレンダーから削除」ボタンを表示しない', () => {
      renderModal()
      expect(
        screen.queryByRole('button', { name: 'カレンダーから削除' }),
      ).not.toBeInTheDocument()
    })
  })

  describe('カレンダーから削除（購読中の予定）', () => {
    it('「カレンダーから削除」ボタン押下で確認ダイアログを表示する', () => {
      renderModal({ event: mockSubscribedEvent })
      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダーから削除' }),
      )
      expect(
        screen.getByText('この予定をカレンダーから削除しますか？'),
      ).toBeInTheDocument()
    })

    it('確認ダイアログで「キャンセル」を押すと確認ダイアログを閉じ、詳細モーダルは開いたままになる', () => {
      const { onClose } = renderModal({ event: mockSubscribedEvent })
      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダーから削除' }),
      )
      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      expect(
        screen.queryByText('この予定をカレンダーから削除しますか？'),
      ).not.toBeInTheDocument()
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
      expect(onClose).not.toHaveBeenCalled()
    })

    it('確認ダイアログで「カレンダーから削除」を押すとdeleteSubscriptionを呼び、成功後にonCloseを呼ぶ', async () => {
      const { deleteSubscription } = await import('../../../api/generated')
      vi.mocked(deleteSubscription).mockResolvedValueOnce({
        data: undefined,
        status: 204,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal({ event: mockSubscribedEvent })
      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダーから削除' }),
      )
      const confirmDialog = screen.getByRole('alertdialog')
      fireEvent.click(
        within(confirmDialog).getByRole('button', {
          name: 'カレンダーから削除',
        }),
      )

      await waitFor(() => {
        expect(deleteSubscription).toHaveBeenCalledWith('subscription-1')
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
      expect(mockToastSuccess).toHaveBeenCalledWith(
        'カレンダーから削除しました',
      )
    })

    it('削除失敗時はエラートーストを表示し、モーダルを閉じない', async () => {
      const { deleteSubscription } = await import('../../../api/generated')
      vi.mocked(deleteSubscription).mockResolvedValueOnce({
        data: { code: 'INTERNAL_ERROR', message: 'error' },
        status: 500,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal({ event: mockSubscribedEvent })
      fireEvent.click(
        screen.getByRole('button', { name: 'カレンダーから削除' }),
      )
      fireEvent.click(
        within(screen.getByRole('alertdialog')).getByRole('button', {
          name: 'カレンダーから削除',
        }),
      )

      await waitFor(() => {
        expect(mockToastError).toHaveBeenCalledWith(
          'サーバーエラーが発生しました。しばらく経ってから再試行してください',
        )
      })
      expect(onClose).not.toHaveBeenCalled()
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
    })
  })

  describe('削除', () => {
    it('削除ボタン押下で確認ダイアログを表示する', () => {
      renderModal()
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      expect(screen.getByText('この予定を削除しますか？')).toBeInTheDocument()
    })

    it('確認ダイアログで「キャンセル」を押すと確認ダイアログを閉じ、詳細モーダルは開いたままになる', () => {
      const { onClose } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      expect(
        screen.queryByText('この予定を削除しますか？'),
      ).not.toBeInTheDocument()
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
      expect(onClose).not.toHaveBeenCalled()
    })

    it('確認ダイアログで「削除」を押すとdeleteEventを呼び、成功後にonCloseを呼ぶ', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      vi.mocked(deleteEvent).mockResolvedValueOnce({
        data: undefined,
        status: 204,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      const confirmDialog = screen.getByRole('alertdialog')
      fireEvent.click(
        within(confirmDialog).getByRole('button', { name: '削除' }),
      )

      await waitFor(() => {
        expect(deleteEvent).toHaveBeenCalledWith('event-1')
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
      expect(mockToastSuccess).toHaveBeenCalled()
    })

    it('削除中は確認ダイアログのキャンセルボタンが無効化される', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      let resolveDelete: (
        value: Awaited<ReturnType<typeof deleteEvent>>,
      ) => void = () => {}
      vi.mocked(deleteEvent).mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveDelete = resolve
          }),
      )

      renderModal()
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      fireEvent.click(
        within(screen.getByRole('alertdialog')).getByRole('button', {
          name: '削除',
        }),
      )

      await waitFor(() => {
        expect(
          screen.getByRole('button', { name: 'キャンセル' }),
        ).toBeDisabled()
      })
      expect(
        within(screen.getByRole('alertdialog')).getByRole('button', {
          name: '削除',
        }),
      ).toHaveAttribute('aria-busy', 'true')

      resolveDelete({
        data: undefined,
        status: 204,
        headers: new Headers(),
      } as never)
    })

    it('削除失敗時はエラートーストを表示し、モーダルを閉じない', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      vi.mocked(deleteEvent).mockResolvedValueOnce({
        data: { code: 'INTERNAL_ERROR', message: 'error' },
        status: 500,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      fireEvent.click(
        within(screen.getByRole('alertdialog')).getByRole('button', {
          name: '削除',
        }),
      )

      await waitFor(() => {
        expect(mockToastError).toHaveBeenCalledWith(
          'サーバーエラーが発生しました。しばらく経ってから再試行してください',
        )
      })
      expect(onClose).not.toHaveBeenCalled()
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
    })
  })

  describe('削除（繰り返し予定）', () => {
    const mockRecurringEvent: EventResponse = {
      ...mockEvent,
      recurringSeries: {
        id: 'series-1',
        pattern: { type: 'weekly' },
        end: { type: 'count', count: 10 },
        timezone: 'Asia/Tokyo',
      },
    }

    function openScopeDialog() {
      const result = renderModal({ event: mockRecurringEvent })
      fireEvent.click(screen.getByRole('button', { name: '削除' }))
      return result
    }

    it('削除ボタン押下で削除範囲の選択ダイアログを表示し、通常の確認ダイアログは表示しない', () => {
      openScopeDialog()
      expect(screen.getByText('繰り返し予定の削除')).toBeInTheDocument()
      expect(
        screen.queryByText('この予定を削除しますか？'),
      ).not.toBeInTheDocument()
    })

    it.each([
      ['この予定のみ削除', 'single'],
      ['以降すべて削除', 'future'],
      ['すべて削除', 'all'],
    ] as const)(
      '「%s」を押すと scope=%s で deleteEvent を呼び、成功後に onClose を呼ぶ',
      async (name, scope) => {
        const { deleteEvent } = await import('../../../api/generated')
        vi.mocked(deleteEvent).mockClear()
        vi.mocked(deleteEvent).mockResolvedValueOnce({
          data: undefined,
          status: 204,
          headers: new Headers(),
        } as never)

        const { onClose } = openScopeDialog()
        fireEvent.click(screen.getByRole('button', { name }))

        await waitFor(() => {
          expect(deleteEvent).toHaveBeenCalledWith('event-1', { scope })
        })
        await waitFor(() => expect(onClose).toHaveBeenCalled())
        expect(mockToastSuccess).toHaveBeenCalledWith('予定を削除しました')
      },
    )

    it('「キャンセル」を押すとダイアログを閉じ、詳細モーダルは開いたままになる', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      vi.mocked(deleteEvent).mockClear()
      const { onClose } = openScopeDialog()

      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))

      await waitFor(() => {
        expect(screen.queryByText('繰り返し予定の削除')).not.toBeInTheDocument()
      })
      expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
      expect(onClose).not.toHaveBeenCalled()
      expect(deleteEvent).not.toHaveBeenCalled()
    })

    it.each([
      [
        '404',
        { status: 404, data: { code: 'NOT_FOUND', message: 'not found' } },
        '予定が見つかりませんでした（削除された可能性があります）',
      ],
      [
        '400',
        {
          status: 400,
          data: { code: 'VALIDATION_ERROR', message: 'invalid' },
        },
        '入力内容を確認してください',
      ],
    ])(
      'APIが%sを返したとき、ダイアログ内にエラーを表示しモーダル・ダイアログを閉じない',
      async (_label, response, message) => {
        const { deleteEvent } = await import('../../../api/generated')
        mockToastError.mockClear()
        vi.mocked(deleteEvent).mockResolvedValueOnce({
          ...response,
          headers: new Headers(),
        } as never)

        const { onClose } = openScopeDialog()
        fireEvent.click(
          screen.getByRole('button', { name: 'この予定のみ削除' }),
        )

        const alert = await screen.findByRole('alert')
        expect(alert).toHaveTextContent(message)
        expect(screen.getByRole('alertdialog')).toBeInTheDocument()
        expect(screen.getByText('デザインレビュー')).toBeInTheDocument()
        expect(onClose).not.toHaveBeenCalled()
        expect(mockToastError).not.toHaveBeenCalled()
      },
    )

    it('通信エラー時、ダイアログ内にエラーを表示しトーストを出さない', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      mockToastError.mockClear()
      vi.mocked(deleteEvent).mockRejectedValueOnce(new TypeError('fetch'))

      const { onClose } = openScopeDialog()
      fireEvent.click(screen.getByRole('button', { name: 'すべて削除' }))

      expect(await screen.findByRole('alert')).toHaveTextContent(
        '予定の削除に失敗しました',
      )
      expect(onClose).not.toHaveBeenCalled()
      expect(mockToastError).not.toHaveBeenCalled()
    })

    it('削除中はダイアログのボタンがすべて無効になる', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      let resolveDelete: (
        value: Awaited<ReturnType<typeof deleteEvent>>,
      ) => void = () => {}
      vi.mocked(deleteEvent).mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveDelete = resolve
          }),
      )

      openScopeDialog()
      fireEvent.click(screen.getByRole('button', { name: '以降すべて削除' }))

      await waitFor(() => {
        expect(
          screen.getByRole('button', { name: '以降すべて削除' }),
        ).toHaveAttribute('aria-busy', 'true')
      })
      for (const name of ['この予定のみ削除', 'すべて削除', 'キャンセル']) {
        expect(screen.getByRole('button', { name })).toBeDisabled()
      }

      resolveDelete({
        data: undefined,
        status: 204,
        headers: new Headers(),
      } as never)
    })

    it('エラー表示後にダイアログを閉じて開き直すとエラーが消えている', async () => {
      const { deleteEvent } = await import('../../../api/generated')
      vi.mocked(deleteEvent).mockResolvedValueOnce({
        data: { code: 'NOT_FOUND', message: 'not found' },
        status: 404,
        headers: new Headers(),
      } as never)

      openScopeDialog()
      fireEvent.click(screen.getByRole('button', { name: 'この予定のみ削除' }))
      await screen.findByRole('alert')

      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      await waitFor(() => {
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
      })
      fireEvent.click(screen.getByRole('button', { name: '削除' }))

      expect(screen.getByText('繰り返し予定の削除')).toBeInTheDocument()
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })
  })
})
