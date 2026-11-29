import type { Page } from '@playwright/test'
import { expect, type TestUser, test } from '../fixtures'
import { monthDayCell } from '../support/calendar'
import {
  atFixedDay,
  fixedDayInputValue,
  NEXT_DAY_OFFSET,
  nextDayAt,
  TIMEZONE_ID,
} from '../support/clock'

const TITLE = '毎日の朝会'
const EDITED_TITLE = '変更後の朝会'
const RECURRING_ICON = { name: '繰り返し予定' } as const

// シリーズは FIXED_NOW の翌日から毎日3回。編集・削除は2回目を対象にする。
// 最初の回では「以降すべて」が「すべて」と同じ結果になり、範囲ごとの違いが出ないため
const FIRST = NEXT_DAY_OFFSET
const SECOND = NEXT_DAY_OFFSET + 1
const THIRD = NEXT_DAY_OFFSET + 2
const AFTER_LAST = NEXT_DAY_OFFSET + 3

async function createDailySeries(user: TestUser): Promise<void> {
  await user.api.createEvent({
    title: TITLE,
    startAt: atFixedDay(nextDayAt(14)),
    endAt: atFixedDay(nextDayAt(15)),
    // 画面から作った場合と同じ日付で各回を作るため、ブラウザと同じタイムゾーンにする
    recurrence: {
      pattern: { type: 'daily' },
      end: { type: 'count', count: 3 },
      timezone: TIMEZONE_ID,
    },
  })
}

/** 指定日のセルに、指定タイトルの回が繰り返しアイコン付き（または無し）で1件だけ表示されていることを確かめる */
async function expectOccurrence(
  page: Page,
  dayOffset: number,
  title: string,
  { recurring }: { recurring: boolean },
): Promise<void> {
  const cell = monthDayCell(page, dayOffset)
  await expect(cell.getByText(title, { exact: true })).toHaveCount(1)
  await expect(cell.getByRole('img', RECURRING_ICON)).toHaveCount(
    recurring ? 1 : 0,
  )
}

async function expectNoEvent(page: Page, dayOffset: number): Promise<void> {
  const cell = monthDayCell(page, dayOffset)
  // セル自体が見つからないと、0件の確認が何も確かめずに通るため
  await expect(cell).toBeVisible()
  await expect(cell.getByText(TITLE, { exact: true })).toHaveCount(0)
  await expect(cell.getByText(EDITED_TITLE, { exact: true })).toHaveCount(0)
}

async function openOccurrence(page: Page, dayOffset: number) {
  await monthDayCell(page, dayOffset).getByText(TITLE, { exact: true }).click()
  return page.getByRole('dialog', { name: TITLE })
}

const openSecondOccurrence = (page: Page) => openOccurrence(page, SECOND)

/** 詳細モーダルに、用意したシリーズの繰り返し設定の要約が表示されることを確かめる */
async function expectSeriesSummary(
  page: Page,
  dayOffset: number,
): Promise<void> {
  const detail = await openOccurrence(page, dayOffset)
  await expect(detail.getByText('毎日・3回', { exact: true })).toBeVisible()
}

async function editSecondOccurrenceTitle(
  page: Page,
  scope: 'この予定のみ変更' | '以降すべて変更' | 'すべて変更',
): Promise<void> {
  const detail = await openSecondOccurrence(page)
  await detail.getByRole('button', { name: '編集', exact: true }).click()

  // 繰り返し設定を変えずに開始日を変えると「この予定のみ変更」しか選べないため、タイトルだけを変える
  const form = page.getByRole('dialog', { name: '予定を編集' })
  await form.getByLabel('タイトル').fill(EDITED_TITLE)
  await form.getByRole('button', { name: '保存', exact: true }).click()

  const scopeDialog = page.getByRole('alertdialog', {
    name: '繰り返し予定の変更',
  })
  await scopeDialog.getByRole('button', { name: scope, exact: true }).click()

  await expect(scopeDialog).toBeHidden()
  await expect(form).toBeHidden()
}

async function deleteSecondOccurrence(
  page: Page,
  scope: 'この予定のみ削除' | '以降すべて削除' | 'すべて削除',
): Promise<void> {
  const detail = await openSecondOccurrence(page)
  await detail.getByRole('button', { name: '削除', exact: true }).click()

  const scopeDialog = page.getByRole('alertdialog', {
    name: '繰り返し予定の削除',
  })
  await scopeDialog.getByRole('button', { name: scope, exact: true }).click()

  await expect(scopeDialog).toBeHidden()
  await expect(detail).toBeHidden()
}

test.describe('繰り返し予定', () => {
  test('フォームから繰り返し予定を作成すると、各回がカレンダーに表示される', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)

    await page.getByRole('button', { name: '新規作成', exact: true }).click()
    const form = page.getByRole('dialog', { name: '予定を作成' })
    await form.getByLabel('タイトル').fill(TITLE)
    await form.getByLabel('開始日時').fill(fixedDayInputValue(nextDayAt(14)))
    await form.getByLabel('終了日時').fill(fixedDayInputValue(nextDayAt(15)))
    // 選択肢は Select のポップアップとしてフォームの外に描画される
    await form.getByRole('combobox', { name: '繰り返し' }).click()
    await page.getByRole('option', { name: '毎日', exact: true }).click()
    await form.getByRole('combobox', { name: '終了' }).click()
    await page.getByRole('option', { name: '回数を指定', exact: true }).click()
    await form.getByLabel('回数').fill('3')
    await form.getByRole('button', { name: '保存', exact: true }).click()

    await expect(form).toBeHidden()
    await expectOccurrence(page, FIRST, TITLE, { recurring: true })
    await expectOccurrence(page, SECOND, TITLE, { recurring: true })
    await expectOccurrence(page, THIRD, TITLE, { recurring: true })
    await expectNoEvent(page, AFTER_LAST)

    await expectSeriesSummary(page, SECOND)
  })

  test.describe('用意したシリーズの編集・削除', () => {
    test.beforeEach(async ({ user, signIn }) => {
      await createDailySeries(user)
      await signIn(user)
    })

    test.describe('編集', () => {
      test('「この予定のみ変更」では、その回だけが単発の予定として変わる', async ({
        page,
      }) => {
        await editSecondOccurrenceTitle(page, 'この予定のみ変更')

        // 変わった回を先に確かめて再取得を待ち、変わらない回が再取得前の表示で通らないようにする
        await expectOccurrence(page, SECOND, EDITED_TITLE, { recurring: false })
        await expectOccurrence(page, FIRST, TITLE, { recurring: true })
        await expectOccurrence(page, THIRD, TITLE, { recurring: true })
        // 切り離して回が減っても、要約の回数は設定した3回のまま
        await expectSeriesSummary(page, FIRST)
      })

      test('「以降すべて変更」では、その回以降が変わる', async ({ page }) => {
        await editSecondOccurrenceTitle(page, '以降すべて変更')

        await expectOccurrence(page, SECOND, EDITED_TITLE, { recurring: true })
        await expectOccurrence(page, THIRD, EDITED_TITLE, { recurring: true })
        await expectOccurrence(page, FIRST, TITLE, { recurring: true })
        // 新しいシリーズは元のシリーズの残りの回数（2回）になり、回が増えない
        await expectNoEvent(page, AFTER_LAST)
      })

      test('「すべて変更」では、すべての回が変わる', async ({ page }) => {
        await editSecondOccurrenceTitle(page, 'すべて変更')

        await expectOccurrence(page, FIRST, EDITED_TITLE, { recurring: true })
        await expectOccurrence(page, SECOND, EDITED_TITLE, { recurring: true })
        await expectOccurrence(page, THIRD, EDITED_TITLE, { recurring: true })
        await expectNoEvent(page, AFTER_LAST)
      })
    })

    test.describe('削除', () => {
      test('「この予定のみ削除」では、その回だけが消える', async ({ page }) => {
        await deleteSecondOccurrence(page, 'この予定のみ削除')

        await expectNoEvent(page, SECOND)
        await expectOccurrence(page, FIRST, TITLE, { recurring: true })
        await expectOccurrence(page, THIRD, TITLE, { recurring: true })
        // 削除して回が減っても、要約の回数は設定した3回のまま
        await expectSeriesSummary(page, FIRST)
      })

      test('「以降すべて削除」では、その回以降が消える', async ({ page }) => {
        await deleteSecondOccurrence(page, '以降すべて削除')

        await expectNoEvent(page, SECOND)
        await expectNoEvent(page, THIRD)
        await expectOccurrence(page, FIRST, TITLE, { recurring: true })
      })

      test('「すべて削除」では、すべての回が消える', async ({ page }) => {
        await deleteSecondOccurrence(page, 'すべて削除')

        await expectNoEvent(page, FIRST)
        await expectNoEvent(page, SECOND)
        await expectNoEvent(page, THIRD)
      })
    })
  })
})
