import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import i18n from 'i18next'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  EventResponse,
  RecurringSeriesResponse,
  TagResponse,
} from '../../../api/generated'
import {
  createEvent,
  createTag,
  listTags,
  updateEvent,
} from '../../../api/generated'
import { eventsKeys, tagsKeys } from '../../../lib/queryKeys'
import { toDateTimeLocalValue } from '../utils'
import EventFormModal from './EventFormModal'

vi.mock('../../../api/generated', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../../api/generated')>()
  return {
    ...actual,
    createEvent: vi.fn(),
    updateEvent: vi.fn(),
    listTags: vi.fn(),
    createTag: vi.fn(),
  }
})

const workTag: TagResponse = {
  id: 'tag-1',
  name: '仕事',
  color: 'blue',
  eventCount: 0,
}
const hobbyTag: TagResponse = {
  id: 'tag-2',
  name: '趣味',
  color: 'green',
  eventCount: 0,
}

beforeEach(() => {
  vi.mocked(createEvent).mockReset()
  vi.mocked(updateEvent).mockReset()
  vi.mocked(createTag).mockReset()
  vi.mocked(listTags).mockReset()
  vi.mocked(listTags).mockResolvedValue({
    data: { tags: [workTag, hobbyTag] },
    status: 200,
    headers: new Headers(),
  } as never)
  mockToastError.mockClear()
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

const existingEvent: EventResponse = {
  id: 'event-1',
  title: 'デザインレビュー',
  description: 'メモ',
  startAt: '2026-09-22T01:00:00.000Z',
  endAt: '2026-09-22T02:00:00.000Z',
  location: '会議室A',
  url: 'https://example.com',
  isSubscribed: false,
  subscriptionId: null,
  tags: [],
  recurringSeries: null,
}

function renderModal(
  props: Partial<React.ComponentProps<typeof EventFormModal>> = {},
) {
  const onClose = vi.fn()
  render(
    <EventFormModal
      open={true}
      mode="create"
      event={null}
      onClose={onClose}
      {...props}
    />,
    { wrapper: createWrapper() },
  )
  return { onClose }
}

describe('EventFormModal', () => {
  describe('表示', () => {
    it('createモードのとき「予定を作成」を表示する', () => {
      renderModal({ mode: 'create', event: null })
      expect(screen.getByText('予定を作成')).toBeInTheDocument()
    })

    it('editモードのとき「予定を編集」と既存の値を表示する', () => {
      renderModal({ mode: 'edit', event: existingEvent })
      expect(screen.getByText('予定を編集')).toBeInTheDocument()
      expect(screen.getByDisplayValue('デザインレビュー')).toBeInTheDocument()
      expect(screen.getByDisplayValue('メモ')).toBeInTheDocument()
      expect(screen.getByDisplayValue('会議室A')).toBeInTheDocument()
      expect(
        screen.getByDisplayValue('https://example.com'),
      ).toBeInTheDocument()
    })

    it('openがfalseのとき何も表示しない', () => {
      renderModal({ open: false })
      expect(screen.queryByText('予定を作成')).not.toBeInTheDocument()
    })

    it('createモードでinitialStartが渡された場合、開始日時の初期値に設定する', () => {
      const initialStart = new Date(2026, 8, 22, 14, 30)
      renderModal({ mode: 'create', event: null, initialStart })
      expect(screen.getByLabelText('開始日時')).toHaveValue('2026-09-22T14:30')
    })
  })

  describe('バリデーション', () => {
    it('タイトルが空の場合はエラーを表示し送信しない', async () => {
      renderModal()
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => {
        expect(
          screen.getByText('タイトルを入力してください'),
        ).toBeInTheDocument()
      })
      expect(createEvent).not.toHaveBeenCalled()
    })

    it('終了日時が開始日時以前の場合はエラーを表示する', async () => {
      renderModal()
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: 'テスト予定' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-22T10:00' },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: '2026-09-22T09:00' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => {
        expect(
          screen.getByText('終了日時は開始日時より後に設定してください'),
        ).toBeInTheDocument()
      })
    })

    it('表示中のバリデーションエラーは言語切り替え後に翻訳し直される', async () => {
      renderModal()
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => {
        expect(
          screen.getByText('タイトルを入力してください'),
        ).toBeInTheDocument()
      })
      await i18n.changeLanguage('en')
      await waitFor(() => {
        expect(screen.getByText('Title is required')).toBeInTheDocument()
      })
    })
  })

  describe('送信', () => {
    it('createモードで保存するとcreateEventを呼び、成功後にonCloseを呼ぶ', async () => {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: { ...existingEvent, id: 'new-event' },
        status: 201,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal({ mode: 'create', event: null })
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '新しい予定' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-22T10:00' },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: '2026-09-22T11:00' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(createEvent).toHaveBeenCalledWith(
          expect.objectContaining({ title: '新しい予定' }),
        )
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
      expect(mockToastSuccess).toHaveBeenCalled()
    })

    it('editモードで保存するとupdateEventをidつきで呼ぶ', async () => {
      vi.mocked(updateEvent).mockResolvedValueOnce({
        data: existingEvent,
        status: 200,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal({
        mode: 'edit',
        event: existingEvent,
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(updateEvent).toHaveBeenCalledWith(
          'event-1',
          expect.objectContaining({ title: 'デザインレビュー' }),
        )
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
    })

    it('保存失敗時はエラートーストを表示しモーダルを閉じない', async () => {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: { code: 'VALIDATION_ERROR', message: 'Validation error' },
        status: 400,
        headers: new Headers(),
      } as never)

      const { onClose } = renderModal({ mode: 'create', event: null })
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '新しい予定' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-22T10:00' },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: '2026-09-22T11:00' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(mockToastError).toHaveBeenCalledWith(
          '入力内容を確認してください',
        )
      })
      expect(onClose).not.toHaveBeenCalled()
    })
  })

  describe('タグ', () => {
    function fillRequiredFields() {
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '新しい予定' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-22T10:00' },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: '2026-09-22T11:00' },
      })
    }

    async function openTagList() {
      fireEvent.click(screen.getByRole('button', { name: 'タグを選択' }))
      await waitFor(() => expect(screen.getAllByRole('dialog')).toHaveLength(2))
      return screen.getAllByRole('dialog')[1]
    }

    function tagGroup() {
      return screen.getByRole('group', { name: 'タグ' })
    }

    it('createモードで選択した順に tagIds を送る', async () => {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: existingEvent,
        status: 201,
        headers: new Headers(),
      } as never)
      renderModal({ mode: 'create', event: null })
      fillRequiredFields()

      const list = await openTagList()
      fireEvent.click(
        await within(list).findByRole('checkbox', { name: '趣味' }),
      )
      fireEvent.click(within(list).getByRole('checkbox', { name: '仕事' }))
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(createEvent).toHaveBeenCalledWith(
          expect.objectContaining({ tagIds: ['tag-2', 'tag-1'] }),
        )
      })
    })

    it('editモードでは既存のタグを初期選択し、updateEvent に tagIds を送る', async () => {
      vi.mocked(updateEvent).mockResolvedValueOnce({
        data: existingEvent,
        status: 200,
        headers: new Headers(),
      } as never)
      renderModal({
        mode: 'edit',
        event: {
          ...existingEvent,
          tags: [{ id: 'tag-2', name: '趣味', color: 'green' }],
        },
      })

      expect(
        within(tagGroup()).getByRole('button', { name: '趣味を外す' }),
      ).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(updateEvent).toHaveBeenCalledWith(
          'event-1',
          expect.objectContaining({ tagIds: ['tag-2'] }),
        )
      })
    })

    it('共有から追加した予定の編集ではタグ選択欄を表示せず、tagIds を送らない', async () => {
      vi.mocked(updateEvent).mockResolvedValueOnce({
        data: existingEvent,
        status: 200,
        headers: new Headers(),
      } as never)
      renderModal({
        mode: 'edit',
        event: {
          ...existingEvent,
          isSubscribed: true,
          subscriptionId: 'sub-1',
        },
      })

      expect(
        screen.queryByRole('group', { name: 'タグ' }),
      ).not.toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => expect(updateEvent).toHaveBeenCalled())
      expect(vi.mocked(updateEvent).mock.calls[0][1]).not.toHaveProperty(
        'tagIds',
      )
    })

    it('タグ選択欄でタグを作成しても予定は保存しない', async () => {
      const newTag: TagResponse = {
        id: 'tag-new',
        name: '新規',
        color: 'red',
        eventCount: 0,
      }
      vi.mocked(createTag).mockImplementationOnce(async () => {
        vi.mocked(listTags).mockResolvedValue({
          data: { tags: [workTag, hobbyTag, newTag] },
          status: 200,
          headers: new Headers(),
        } as never)
        return { data: newTag, status: 201, headers: new Headers() } as never
      })
      renderModal({ mode: 'create', event: null })
      fillRequiredFields()

      const list = await openTagList()
      fireEvent.click(
        await within(list).findByRole('button', { name: '新しいタグを作成' }),
      )
      fireEvent.change(within(list).getByLabelText('タグ名'), {
        target: { value: '新規' },
      })
      fireEvent.click(within(list).getByRole('button', { name: '保存' }))

      expect(
        await within(tagGroup()).findByRole('button', { name: '新規を外す' }),
      ).toBeInTheDocument()
      expect(createEvent).not.toHaveBeenCalled()
    })

    it('削除済みのタグが選択されていたら tagIds 欄にエラーを表示し、トーストは出さない', async () => {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [
            { field: 'tagIds', code: 'NOT_FOUND', message: 'not found' },
          ],
        },
        status: 400,
        headers: new Headers(),
      } as never)
      const { onClose } = renderModal({ mode: 'create', event: null })
      fillRequiredFields()

      const list = await openTagList()
      fireEvent.click(
        await within(list).findByRole('checkbox', { name: '仕事' }),
      )
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      expect(
        await screen.findByText(
          '削除されたタグが選択されています。外してから保存してください',
        ),
      ).toBeInTheDocument()
      expect(mockToastError).not.toHaveBeenCalled()
      expect(onClose).not.toHaveBeenCalled()
    })
  })

  describe('キャンセル', () => {
    it('キャンセルボタンでonCloseを呼ぶ', () => {
      const { onClose } = renderModal()
      fireEvent.click(screen.getByRole('button', { name: 'キャンセル' }))
      expect(onClose).toHaveBeenCalled()
    })
  })

  describe('再オープン時のリセット', () => {
    it('入力後に閉じて同じmode/eventで再度開くと入力値がリセットされる', () => {
      const onClose = vi.fn()
      const { rerender } = render(
        <EventFormModal
          open={true}
          mode="create"
          event={null}
          onClose={onClose}
        />,
        { wrapper: createWrapper() },
      )
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '一時的なタイトル' },
      })
      expect(screen.getByDisplayValue('一時的なタイトル')).toBeInTheDocument()

      rerender(
        <EventFormModal
          open={false}
          mode="create"
          event={null}
          onClose={onClose}
        />,
      )
      rerender(
        <EventFormModal
          open={true}
          mode="create"
          event={null}
          onClose={onClose}
        />,
      )

      expect(
        screen.queryByDisplayValue('一時的なタイトル'),
      ).not.toBeInTheDocument()
      expect(screen.getByLabelText('タイトル')).toHaveValue('')
    })
  })

  describe('繰り返し', () => {
    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone

    function fillFields(startDate = '2026-09-22') {
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '定例' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: `${startDate}T10:00` },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: `${startDate}T11:00` },
      })
    }

    async function selectOption(label: string, option: string) {
      fireEvent.click(screen.getByRole('combobox', { name: label }))
      const item = await screen.findByRole('option', { name: option })
      // Base UI only accepts a mouse click on an item that the pointer went
      // down on, so the press has to come before the click.
      fireEvent.pointerDown(item)
      fireEvent.click(item)
      await waitFor(() =>
        expect(screen.queryByRole('option')).not.toBeInTheDocument(),
      )
    }

    function mockCreated() {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: { ...existingEvent, id: 'new-event' },
        status: 201,
        headers: new Headers(),
      } as never)
    }

    function mockValidationError(field: string, code: string) {
      vi.mocked(createEvent).mockResolvedValueOnce({
        data: {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [{ field, code, message: 'invalid' }],
        },
        status: 400,
        headers: new Headers(),
      } as never)
    }

    it('「繰り返し」の初期値は「繰り返さない」で、「終了」欄は表示しない', () => {
      renderModal()
      expect(
        screen.getByRole('combobox', { name: '繰り返し' }),
      ).toHaveTextContent('繰り返さない')
      expect(
        screen.queryByRole('combobox', { name: '終了' }),
      ).not.toBeInTheDocument()
    })

    it('選択肢のラベルに開始日時の曜日・日付を含め、第N曜日は開始日に当てはまる候補だけを出す', async () => {
      renderModal()
      fillFields('2026-09-29')
      fireEvent.click(screen.getByRole('combobox', { name: '繰り返し' }))

      const names = (await screen.findAllByRole('option')).map(
        (option) => option.textContent,
      )
      expect(names).toEqual([
        '繰り返さない',
        '毎日',
        '毎週 火曜日',
        '隔週 火曜日',
        '毎月 29日',
        '毎月 最終火曜日',
      ])
    })

    it('パターンを選ぶと「終了」欄が「無期限」で表示され、終了条件に応じた入力欄を出す', async () => {
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎週 火曜日')

      expect(screen.getByRole('combobox', { name: '終了' })).toHaveTextContent(
        '無期限',
      )
      expect(screen.queryByLabelText('終了日')).not.toBeInTheDocument()
      expect(screen.queryByLabelText('回数')).not.toBeInTheDocument()

      await selectOption('終了', '終了日を指定')
      expect(screen.getByLabelText('終了日')).toBeInTheDocument()
      expect(screen.queryByLabelText('回数')).not.toBeInTheDocument()

      await selectOption('終了', '回数を指定')
      expect(screen.getByLabelText('回数')).toBeInTheDocument()
      expect(screen.queryByLabelText('終了日')).not.toBeInTheDocument()
    })

    it('毎週・無期限で保存すると recurrence と端末のタイムゾーンを付けて createEvent を呼ぶ', async () => {
      mockCreated()
      const { onClose } = renderModal()
      fillFields()
      await selectOption('繰り返し', '毎週 火曜日')
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(createEvent).toHaveBeenCalledWith(
          expect.objectContaining({
            recurrence: {
              pattern: { type: 'weekly' },
              end: { type: 'indefinite' },
              timezone,
            },
          }),
        )
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
    })

    it('第N曜日と回数をリクエストに変換する', async () => {
      mockCreated()
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎月 第4火曜日')
      await selectOption('終了', '回数を指定')
      fireEvent.change(screen.getByLabelText('回数'), {
        target: { value: '10' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(createEvent).toHaveBeenCalledWith(
          expect.objectContaining({
            recurrence: {
              pattern: { type: 'monthly_nth_weekday', monthlyNth: '4' },
              end: { type: 'count', count: 10 },
              timezone,
            },
          }),
        )
      })
    })

    it('終了日をリクエストに変換する', async () => {
      mockCreated()
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎日')
      await selectOption('終了', '終了日を指定')
      fireEvent.change(screen.getByLabelText('終了日'), {
        target: { value: '2027-03-31' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => {
        expect(createEvent).toHaveBeenCalledWith(
          expect.objectContaining({
            recurrence: {
              pattern: { type: 'daily' },
              end: { type: 'until_date', untilDate: '2027-03-31' },
              timezone,
            },
          }),
        )
      })
    })

    it('「繰り返さない」のときは recurrence を送らない', async () => {
      mockCreated()
      renderModal()
      fillFields()
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      await waitFor(() => expect(createEvent).toHaveBeenCalled())
      expect(vi.mocked(createEvent).mock.calls[0][0]).not.toHaveProperty(
        'recurrence',
      )
    })

    it('回数のバリデーションエラーをインラインで表示し、createEvent を呼ばない', async () => {
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎日')
      await selectOption('終了', '回数を指定')
      fireEvent.change(screen.getByLabelText('回数'), {
        target: { value: '1' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      expect(
        await screen.findByText('回数は2以上の整数で入力してください'),
      ).toBeInTheDocument()
      expect(createEvent).not.toHaveBeenCalled()
    })

    it('終了日のバリデーションエラーをインラインで表示し、createEvent を呼ばない', async () => {
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎日')
      await selectOption('終了', '終了日を指定')
      fireEvent.change(screen.getByLabelText('終了日'), {
        target: { value: '2026-09-21' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))

      expect(
        await screen.findByText('終了日は開始日以降に設定してください'),
      ).toBeInTheDocument()
      expect(createEvent).not.toHaveBeenCalled()
    })

    it('「終了日を指定」に切り替えた直後は、まだ入力していない終了日にエラーを出さない', async () => {
      renderModal()
      fillFields()
      await selectOption('繰り返し', '毎週 火曜日')
      // A browser blurs the trigger when the popup takes focus, which marks
      // the field as touched; jsdom does not, so blur it by hand.
      fireEvent.blur(screen.getByRole('combobox', { name: '終了' }))
      await selectOption('終了', '終了日を指定')

      expect(screen.getByLabelText('終了日')).toHaveAttribute(
        'aria-invalid',
        'false',
      )
      expect(
        screen.queryByText('終了日を入力してください'),
      ).not.toBeInTheDocument()
    })

    async function submitUntilDate() {
      fillFields('2026-09-30')
      await selectOption('繰り返し', '毎月 30日')
      await selectOption('終了', '終了日を指定')
      fireEvent.change(screen.getByLabelText('終了日'), {
        target: { value: '2026-10-29' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
    }

    async function submitCount() {
      fillFields()
      await selectOption('繰り返し', '毎日')
      await selectOption('終了', '回数を指定')
      fireEvent.change(screen.getByLabelText('回数'), {
        target: { value: '800' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
    }

    it.each([
      [
        'recurrence.end.count',
        'OUT_OF_RANGE',
        submitCount,
        '開始日から2年以内に収まる回数にしてください',
      ],
      [
        'recurrence.end.untilDate',
        'OUT_OF_RANGE',
        submitUntilDate,
        '終了日は開始日から2年以内の日付に設定してください',
      ],
      [
        'recurrence',
        'TOO_FEW_OCCURRENCES',
        submitUntilDate,
        'この条件では繰り返しが2回以上になりません',
      ],
    ])(
      'サーバーが %s を %s と判定したら、入力欄ではなく繰り返し設定のメッセージとして表示し、トーストは出さない',
      async (field, code, submit, message) => {
        mockValidationError(field, code)
        const { onClose } = renderModal()
        await submit()

        expect(await screen.findByRole('alert')).toHaveTextContent(message)
        for (const input of screen.queryAllByRole('spinbutton')) {
          expect(input).toHaveAttribute('aria-invalid', 'false')
        }
        expect(
          screen.queryByLabelText('終了日')?.getAttribute('aria-invalid') ??
            'false',
        ).toBe('false')
        expect(mockToastError).not.toHaveBeenCalled()
        expect(onClose).not.toHaveBeenCalled()
      },
    )

    it('サーバーのメッセージは「繰り返し」を変えても残り、次の保存で消える', async () => {
      mockValidationError('recurrence', 'TOO_FEW_OCCURRENCES')
      const { onClose } = renderModal()
      await submitUntilDate()
      await screen.findByRole('alert')

      await selectOption('繰り返し', '毎週 水曜日')
      expect(screen.getByRole('alert')).toHaveTextContent(
        'この条件では繰り返しが2回以上になりません',
      )

      let respond: (value: unknown) => void = () => {}
      vi.mocked(createEvent).mockReturnValueOnce(
        new Promise((resolve) => {
          respond = resolve
        }) as never,
      )
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() =>
        expect(screen.queryByRole('alert')).not.toBeInTheDocument(),
      )
      respond({
        data: { ...existingEvent, id: 'new-event' },
        status: 201,
        headers: new Headers(),
      })
      await waitFor(() => expect(onClose).toHaveBeenCalled())
    })

    it('「繰り返さない」に変えると、サーバーのメッセージを隠す', async () => {
      mockValidationError('recurrence', 'TOO_FEW_OCCURRENCES')
      renderModal()
      await submitUntilDate()
      await screen.findByRole('alert')

      await selectOption('繰り返し', '繰り返さない')

      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('閉じて開き直すと、サーバーのメッセージは消えている', async () => {
      mockValidationError('recurrence', 'TOO_FEW_OCCURRENCES')
      const props = {
        mode: 'create' as const,
        event: null,
        onClose: vi.fn(),
      }
      const { rerender } = render(<EventFormModal open={true} {...props} />, {
        wrapper: createWrapper(),
      })
      await submitUntilDate()
      await screen.findByRole('alert')

      rerender(<EventFormModal open={false} {...props} />)
      rerender(<EventFormModal open={true} {...props} />)
      await selectOption('繰り返し', '毎日')

      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('言語を切り替えると、サーバーのメッセージは消えずに訳し直される', async () => {
      mockValidationError('recurrence', 'TOO_FEW_OCCURRENCES')
      renderModal()
      await submitUntilDate()
      await screen.findByRole('alert')

      await i18n.changeLanguage('en')

      await waitFor(() =>
        expect(screen.getByRole('alert')).toHaveTextContent(
          'These settings do not produce 2 or more occurrences',
        ),
      )
    })

    it('送信中に「終了」を変えても、サーバーのメッセージを表示し、トーストは出さない', async () => {
      let respond: (value: unknown) => void = () => {}
      vi.mocked(createEvent).mockReturnValueOnce(
        new Promise((resolve) => {
          respond = resolve
        }) as never,
      )
      renderModal()
      await submitUntilDate()
      await waitFor(() => expect(createEvent).toHaveBeenCalled())

      await selectOption('終了', '回数を指定')
      respond({
        data: {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [
            {
              field: 'recurrence',
              code: 'TOO_FEW_OCCURRENCES',
              message: 'invalid',
            },
          ],
        },
        status: 400,
        headers: new Headers(),
      })

      expect(await screen.findByRole('alert')).toHaveTextContent(
        'この条件では繰り返しが2回以上になりません',
      )
      expect(mockToastError).not.toHaveBeenCalled()
    })

    it('開始日を変えて選択中の第N曜日が候補外になると、新しい開始日の候補に置き換える', async () => {
      renderModal()
      fillFields('2026-09-24')
      await selectOption('繰り返し', '毎月 最終木曜日')
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-03T10:00' },
      })

      await waitFor(() => {
        expect(
          screen.getByRole('combobox', { name: '繰り返し' }),
        ).toHaveTextContent('毎月 第1木曜日')
      })
    })

    describe('単発の予定の編集', () => {
      function mockUpdated() {
        vi.mocked(updateEvent).mockResolvedValueOnce({
          data: existingEvent,
          status: 200,
          headers: new Headers(),
        } as never)
      }

      it('「繰り返さない」のままなら recurrence と scope を送らない', async () => {
        mockUpdated()
        renderModal({ mode: 'edit', event: existingEvent })
        expect(
          screen.getByRole('combobox', { name: '繰り返し' }),
        ).toHaveTextContent('繰り返さない')
        fireEvent.click(screen.getByRole('button', { name: '保存' }))

        await waitFor(() => expect(updateEvent).toHaveBeenCalled())
        const payload = vi.mocked(updateEvent).mock.calls[0][1]
        expect(payload).not.toHaveProperty('recurrence')
        expect(payload).not.toHaveProperty('scope')
      })

      it('繰り返しを選んで保存すると、ダイアログを出さず端末のタイムゾーンと scope: single で updateEvent を呼ぶ', async () => {
        mockUpdated()
        const { onClose } = renderModal({ mode: 'edit', event: existingEvent })
        await selectOption('繰り返し', '毎日')
        fireEvent.click(screen.getByRole('button', { name: '保存' }))

        await waitFor(() => expect(updateEvent).toHaveBeenCalled())
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
        expect(vi.mocked(updateEvent).mock.calls[0][1]).toEqual(
          expect.objectContaining({
            recurrence: {
              pattern: { type: 'daily' },
              end: { type: 'indefinite' },
              timezone,
            },
            scope: 'single',
          }),
        )
        await waitFor(() => expect(onClose).toHaveBeenCalled())
      })
    })

    describe('繰り返し予定の回の編集', () => {
      // 2026-09-22 (Tue) 10:00-11:00 in Asia/Tokyo
      const weeklySeries: RecurringSeriesResponse = {
        id: 'series-1',
        pattern: { type: 'weekly' },
        end: { type: 'count', count: 10 },
        timezone: 'Asia/Tokyo',
      }
      const recurringEvent: EventResponse = {
        ...existingEvent,
        recurringSeries: weeklySeries,
      }

      function setStart(iso: string, durationMs = 60 * 60 * 1000) {
        fireEvent.change(screen.getByLabelText('開始日時'), {
          target: { value: toDateTimeLocalValue(iso) },
        })
        fireEvent.change(screen.getByLabelText('終了日時'), {
          target: {
            value: toDateTimeLocalValue(
              new Date(new Date(iso).getTime() + durationMs).toISOString(),
            ),
          },
        })
      }

      async function save() {
        fireEvent.click(screen.getByRole('button', { name: '保存' }))
        return screen.findByRole('alertdialog')
      }

      function mockUpdateResponse(status: number, data: unknown) {
        vi.mocked(updateEvent).mockResolvedValueOnce({
          data,
          status,
          headers: new Headers(),
        } as never)
      }

      it('シリーズの繰り返し設定を初期表示する', () => {
        renderModal({ mode: 'edit', event: recurringEvent })
        expect(
          screen.getByRole('combobox', { name: '繰り返し' }),
        ).toHaveTextContent('毎週 火曜日')
        expect(
          screen.getByRole('combobox', { name: '終了' }),
        ).toHaveTextContent('回数を指定')
        expect(screen.getByLabelText('回数')).toHaveValue(10)
      })

      it('保存すると変更範囲の選択ダイアログを開き、まだ updateEvent を呼ばない', async () => {
        renderModal({ mode: 'edit', event: recurringEvent })
        const dialog = await save()

        for (const name of [
          'この予定のみ変更',
          '以降すべて変更',
          'すべて変更',
        ]) {
          expect(within(dialog).getByRole('button', { name })).toBeEnabled()
        }
        expect(updateEvent).not.toHaveBeenCalled()
      })

      it('繰り返し設定を変えずに範囲を選ぶと、recurrence を送らず scope 付きで updateEvent を呼び、モーダルを閉じる', async () => {
        mockUpdateResponse(200, recurringEvent)
        const { onClose } = renderModal({ mode: 'edit', event: recurringEvent })
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
        )

        await waitFor(() => expect(onClose).toHaveBeenCalled())
        expect(updateEvent).toHaveBeenCalledWith(
          'event-1',
          expect.objectContaining({ scope: 'single' }),
        )
        expect(vi.mocked(updateEvent).mock.calls[0][1]).not.toHaveProperty(
          'recurrence',
        )
      })

      it('同じ日のうちに時刻だけ変えると3つの範囲すべてを選べる', async () => {
        renderModal({ mode: 'edit', event: recurringEvent })
        // 14:00 on the same day in Asia/Tokyo
        setStart('2026-09-22T05:00:00.000Z')
        const dialog = await save()

        for (const name of [
          'この予定のみ変更',
          '以降すべて変更',
          'すべて変更',
        ]) {
          expect(within(dialog).getByRole('button', { name })).toBeEnabled()
        }
      })

      it('繰り返し設定を変えると「この予定のみ変更」は選べず、シリーズのタイムゾーンで recurrence を送る', async () => {
        mockUpdateResponse(200, recurringEvent)
        renderModal({ mode: 'edit', event: recurringEvent })
        fireEvent.change(screen.getByLabelText('回数'), {
          target: { value: '5' },
        })
        const dialog = await save()

        expect(
          within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
        ).toBeDisabled()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )

        await waitFor(() => expect(updateEvent).toHaveBeenCalled())
        expect(vi.mocked(updateEvent).mock.calls[0][1]).toEqual(
          expect.objectContaining({
            recurrence: {
              pattern: { type: 'weekly' },
              end: { type: 'count', count: 5 },
              timezone: 'Asia/Tokyo',
            },
            scope: 'all',
          }),
        )
      })

      it('「繰り返さない」に変えると「以降すべて変更」だけを選べ、recurrence: null を送る', async () => {
        mockUpdateResponse(200, existingEvent)
        renderModal({ mode: 'edit', event: recurringEvent })
        await selectOption('繰り返し', '繰り返さない')
        const dialog = await save()

        expect(
          within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
        ).toBeDisabled()
        expect(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        ).toBeDisabled()
        fireEvent.click(
          within(dialog).getByRole('button', { name: '以降すべて変更' }),
        )

        await waitFor(() => expect(updateEvent).toHaveBeenCalled())
        expect(vi.mocked(updateEvent).mock.calls[0][1]).toEqual(
          expect.objectContaining({ recurrence: null, scope: 'future' }),
        )
      })

      it('開始日を変えると「この予定のみ変更」だけを選べ、注記を表示する', async () => {
        renderModal({ mode: 'edit', event: recurringEvent })
        // the next day in Asia/Tokyo
        setStart('2026-09-23T01:00:00.000Z')
        const dialog = await save()

        expect(
          within(dialog).getByText(
            '繰り返しの日付が変わるため、この予定のみ変更できます',
          ),
        ).toBeInTheDocument()
        expect(
          within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
        ).toBeEnabled()
        expect(
          within(dialog).getByRole('button', { name: '以降すべて変更' }),
        ).toBeDisabled()
        expect(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        ).toBeDisabled()
      })

      it('第N曜日の回を別の週に動かしても「繰り返し」の値を置き換えない', async () => {
        renderModal({
          mode: 'edit',
          event: {
            ...recurringEvent,
            recurringSeries: {
              ...weeklySeries,
              pattern: { type: 'monthly_nth_weekday', monthlyNth: '4' },
            },
          },
        })
        // 2026-09-29 is the last (5th) Tuesday in Asia/Tokyo
        setStart('2026-09-29T01:00:00.000Z')

        const dialog = await save()
        expect(
          screen.getByRole('combobox', { name: '繰り返し', hidden: true }),
        ).toHaveTextContent('毎月 第4火曜日')
        expect(
          within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
        ).toBeEnabled()
      })

      describe('第N曜日の回を別の週に動かしたとき', () => {
        const lastTuesdayEvent: EventResponse = {
          ...recurringEvent,
          // 2026-09-29 (Tue) 10:00 in Asia/Tokyo, the last Tuesday
          startAt: '2026-09-29T01:00:00.000Z',
          endAt: '2026-09-29T02:00:00.000Z',
          recurringSeries: {
            ...weeklySeries,
            pattern: { type: 'monthly_nth_weekday', monthlyNth: 'last' },
          },
        }
        // 2026-09-08 is the 2nd Tuesday in Asia/Tokyo
        const secondTuesday = '2026-09-08T01:00:00.000Z'

        it('終了条件を変えてもシリーズのパターンを選択肢に残し、開始日に当てはまらなければ保存前にエラーにする', async () => {
          renderModal({ mode: 'edit', event: lastTuesdayEvent })
          setStart(secondTuesday)
          await selectOption('終了', '無期限')
          fireEvent.click(screen.getByRole('button', { name: '保存' }))

          expect(
            await screen.findByText(
              '開始日に当てはまらない繰り返しです。繰り返しを選び直してください',
            ),
          ).toBeInTheDocument()
          expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
          expect(
            screen.getByRole('combobox', { name: '繰り返し' }),
          ).toHaveTextContent('毎月 最終火曜日')
        })

        it('エラーの後に開始日に当てはまる第N曜日を選び直すと、ダイアログを開ける', async () => {
          renderModal({ mode: 'edit', event: lastTuesdayEvent })
          setStart(secondTuesday)
          await selectOption('終了', '無期限')
          fireEvent.click(screen.getByRole('button', { name: '保存' }))
          await screen.findByText(
            '開始日に当てはまらない繰り返しです。繰り返しを選び直してください',
          )

          await selectOption('繰り返し', '毎月 第2火曜日')
          const dialog = await save()

          expect(
            within(dialog).getByRole('button', { name: '以降すべて変更' }),
          ).toBeEnabled()
          expect(
            within(dialog).getByRole('button', { name: 'すべて変更' }),
          ).toBeEnabled()
        })

        it('別のパターンを選んでも、シリーズのパターンに戻すと「この予定のみ変更」を選べる', async () => {
          renderModal({ mode: 'edit', event: lastTuesdayEvent })
          setStart(secondTuesday)
          await selectOption('繰り返し', '毎日')
          await selectOption('繰り返し', '毎月 最終火曜日')
          const dialog = await save()

          expect(
            within(dialog).getByRole('button', { name: 'この予定のみ変更' }),
          ).toBeEnabled()
        })
      })

      it('キャンセルするとダイアログだけを閉じ、入力した値を残す', async () => {
        const { onClose } = renderModal({ mode: 'edit', event: recurringEvent })
        fireEvent.change(screen.getByLabelText('タイトル'), {
          target: { value: '変更後' },
        })
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'キャンセル' }),
        )

        await waitFor(() =>
          expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument(),
        )
        expect(screen.getByLabelText('タイトル')).toHaveValue('変更後')
        expect(updateEvent).not.toHaveBeenCalled()
        expect(onClose).not.toHaveBeenCalled()
      })

      it('404 のときダイアログ内にエラーを表示し、ダイアログ・モーダルを閉じない', async () => {
        mockUpdateResponse(404, { code: 'NOT_FOUND', message: 'not found' })
        const { onClose } = renderModal({ mode: 'edit', event: recurringEvent })
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )

        expect(await within(dialog).findByRole('alert')).toHaveTextContent(
          '予定が見つかりませんでした（削除された可能性があります）',
        )
        expect(screen.getByRole('alertdialog')).toBeInTheDocument()
        expect(onClose).not.toHaveBeenCalled()
        expect(mockToastError).not.toHaveBeenCalled()
      })

      it('繰り返し設定の 400 はダイアログ内に同じ文言で表示する', async () => {
        mockUpdateResponse(400, {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [
            {
              field: 'recurrence.end.count',
              code: 'OUT_OF_RANGE',
              message: 'invalid',
            },
          ],
        })
        renderModal({ mode: 'edit', event: recurringEvent })
        fireEvent.change(screen.getByLabelText('回数'), {
          target: { value: '500' },
        })
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )

        expect(await within(dialog).findByRole('alert')).toHaveTextContent(
          '開始日から2年以内に収まる回数にしてください',
        )
        expect(mockToastError).not.toHaveBeenCalled()
      })

      it('日付の変更が拒否された 400 はダイアログ内に専用の文言で表示する', async () => {
        mockUpdateResponse(400, {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [
            {
              field: 'startAt',
              code: 'DATE_CHANGE_NOT_ALLOWED',
              message: 'invalid',
            },
          ],
        })
        renderModal({ mode: 'edit', event: recurringEvent })
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )

        expect(await within(dialog).findByRole('alert')).toHaveTextContent(
          'この予定のみ変更するときだけ、日付を変更できます',
        )
      })

      it('最初の回の日付に当てはまらない第N曜日の 400 はダイアログ内に専用の文言で表示する', async () => {
        mockUpdateResponse(400, {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [
            {
              field: 'recurrence.pattern.monthlyNth',
              code: 'INVALID_FORMAT',
              message: 'invalid',
            },
          ],
        })
        renderModal({ mode: 'edit', event: recurringEvent })
        await selectOption('繰り返し', '毎月 第4火曜日')
        const dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )

        expect(await within(dialog).findByRole('alert')).toHaveTextContent(
          '最初の回の日付に当てはまらない繰り返しです。「以降すべて変更」を選ぶか、繰り返しを選び直してください',
        )
      })

      it('エラー後に開き直したダイアログには前回のエラーを表示しない', async () => {
        mockUpdateResponse(404, { code: 'NOT_FOUND', message: 'not found' })
        renderModal({ mode: 'edit', event: recurringEvent })
        let dialog = await save()
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'すべて変更' }),
        )
        await within(dialog).findByRole('alert')
        fireEvent.click(
          within(dialog).getByRole('button', { name: 'キャンセル' }),
        )
        await waitFor(() =>
          expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument(),
        )

        dialog = await save()
        expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument()
      })
    })
  })

  describe('閉じた後に返った保存の応答', () => {
    type FormProps = Pick<
      React.ComponentProps<typeof EventFormModal>,
      'mode' | 'event'
    >
    const createProps: FormProps = { mode: 'create', event: null }

    function renderReopenable(props: FormProps = createProps) {
      const onClose = vi.fn()
      const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      })
      const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries')
      const view = (open: boolean, current: FormProps) => (
        <QueryClientProvider client={queryClient}>
          <EventFormModal open={open} onClose={onClose} {...current} />
        </QueryClientProvider>
      )
      const { rerender } = render(view(true, props))
      return {
        onClose,
        invalidateQueries,
        close: () => rerender(view(false, props)),
        reopen: (next: FormProps = props) => {
          rerender(view(false, props))
          rerender(view(true, next))
        },
      }
    }

    function pendingUpdate() {
      let respond: (value: unknown) => void = () => {}
      vi.mocked(updateEvent).mockReturnValueOnce(
        new Promise((resolve) => {
          respond = resolve
        }) as never,
      )
      return () =>
        respond({ data: existingEvent, status: 200, headers: new Headers() })
    }

    function pendingCreate() {
      let respond: (value: unknown) => void = () => {}
      vi.mocked(createEvent).mockReturnValueOnce(
        new Promise((resolve) => {
          respond = resolve
        }) as never,
      )
      return (value: unknown) => respond(value)
    }

    async function submitFilledForm() {
      fireEvent.change(screen.getByLabelText('タイトル'), {
        target: { value: '新しい予定' },
      })
      fireEvent.change(screen.getByLabelText('開始日時'), {
        target: { value: '2026-09-22T10:00' },
      })
      fireEvent.change(screen.getByLabelText('終了日時'), {
        target: { value: '2026-09-22T11:00' },
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => expect(createEvent).toHaveBeenCalled())
    }

    function validationError(field: string, code: string) {
      return {
        data: {
          code: 'VALIDATION_ERROR',
          message: 'Validation error',
          details: [{ field, code, message: 'invalid' }],
        },
        status: 400,
        headers: new Headers(),
      }
    }

    beforeEach(() => {
      mockToastSuccess.mockClear()
    })

    it('成功の応答は予定一覧を再取得して成功トーストを出すが、開き直したフォームは閉じない', async () => {
      const respond = pendingCreate()
      const { onClose, invalidateQueries, reopen } = renderReopenable()
      await submitFilledForm()

      reopen()
      respond({
        data: { ...existingEvent, id: 'new-event' },
        status: 201,
        headers: new Headers(),
      })

      await waitFor(() => expect(mockToastSuccess).toHaveBeenCalled())
      expect(invalidateQueries).toHaveBeenCalledWith({
        queryKey: eventsKeys.all,
      })
      expect(onClose).not.toHaveBeenCalled()
    })

    it('同じ予定の編集フォームを開き直していたら、成功の応答で閉じる', async () => {
      const respond = pendingUpdate()
      const { onClose, reopen } = renderReopenable({
        mode: 'edit',
        event: existingEvent,
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => expect(updateEvent).toHaveBeenCalled())

      reopen()
      respond()

      await waitFor(() => expect(onClose).toHaveBeenCalled())
      expect(mockToastSuccess).toHaveBeenCalled()
    })

    it('別の予定の編集フォームを開き直していたら、成功の応答で閉じない', async () => {
      const respond = pendingUpdate()
      const { onClose, reopen } = renderReopenable({
        mode: 'edit',
        event: existingEvent,
      })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => expect(updateEvent).toHaveBeenCalled())

      reopen({ mode: 'edit', event: { ...existingEvent, id: 'event-2' } })
      respond()

      await waitFor(() => expect(mockToastSuccess).toHaveBeenCalled())
      expect(onClose).not.toHaveBeenCalled()
    })

    it('削除済みタグの応答は、開き直したフォームのタグ欄にエラーを出さず、保存の失敗をトーストで知らせる', async () => {
      const respond = pendingCreate()
      const { reopen } = renderReopenable()
      await submitFilledForm()

      reopen()
      respond(validationError('tagIds', 'NOT_FOUND'))

      await waitFor(() =>
        expect(mockToastError).toHaveBeenCalledWith('予定の登録に失敗しました'),
      )
      expect(
        screen.queryByText(
          '削除されたタグが選択されています。外してから保存してください',
        ),
      ).not.toBeInTheDocument()
    })

    it('削除済みタグの応答は、開き直したフォームのタグの選択肢を取り直す', async () => {
      const respond = pendingCreate()
      const { invalidateQueries, reopen } = renderReopenable()
      await submitFilledForm()

      reopen()
      respond(validationError('tagIds', 'NOT_FOUND'))

      await waitFor(() =>
        expect(invalidateQueries).toHaveBeenCalledWith({
          queryKey: tagsKeys.all,
        }),
      )
    })

    it('編集の保存のバリデーションエラーは、予定の更新の失敗としてトーストで知らせる', async () => {
      let respond: (value: unknown) => void = () => {}
      vi.mocked(updateEvent).mockReturnValueOnce(
        new Promise((resolve) => {
          respond = resolve
        }) as never,
      )
      const { close } = renderReopenable({ mode: 'edit', event: existingEvent })
      fireEvent.click(screen.getByRole('button', { name: '保存' }))
      await waitFor(() => expect(updateEvent).toHaveBeenCalled())

      close()
      respond(validationError('tagIds', 'NOT_FOUND'))

      await waitFor(() =>
        expect(mockToastError).toHaveBeenCalledWith('予定の更新に失敗しました'),
      )
    })

    it('繰り返し設定のエラーの応答は、開き直したフォームにメッセージを出さず、保存の失敗をトーストで知らせる', async () => {
      const respond = pendingCreate()
      const { reopen } = renderReopenable()
      await submitFilledForm()

      reopen()
      respond(validationError('recurrence', 'TOO_FEW_OCCURRENCES'))
      await waitFor(() =>
        expect(mockToastError).toHaveBeenCalledWith('予定の登録に失敗しました'),
      )

      fireEvent.click(screen.getByRole('combobox', { name: '繰り返し' }))
      const item = await screen.findByRole('option', { name: '毎日' })
      fireEvent.pointerDown(item)
      fireEvent.click(item)
      await waitFor(() =>
        expect(screen.queryByRole('option')).not.toBeInTheDocument(),
      )

      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('閉じたままのときに通信エラーになったら、保存の失敗をトーストで知らせる', async () => {
      let fail: (reason: unknown) => void = () => {}
      vi.mocked(createEvent).mockReturnValueOnce(
        new Promise((_, reject) => {
          fail = reject
        }) as never,
      )
      const { close } = renderReopenable()
      await submitFilledForm()

      close()
      fail(new TypeError('Failed to fetch'))

      await waitFor(() =>
        expect(mockToastError).toHaveBeenCalledWith('予定の登録に失敗しました'),
      )
    })
  })
})
