import type { Locator, Page } from '@playwright/test'
import { expect, test } from '../fixtures'
import {
  atFixedDay,
  type FixedDayTime,
  fixedDayLabel,
  NEXT_DAY_OFFSET,
  TIMEZONE_ID,
} from '../support/clock'

/** FIXED_NOW の日付からの日数を指定し、その日の14時から15時までの予定の日時を返す */
const eventTimeOn = (dayOffset: number) => ({
  startAt: atFixedDay({ dayOffset, hour: 14 }),
  endAt: atFixedDay({ dayOffset, hour: 15 }),
})

/** カレンダーヘッダーの検索欄から検索し、検索結果パネルを返す */
async function searchEvents(page: Page, keyword: string): Promise<Locator> {
  const form = page.getByRole('search')
  await form.getByRole('textbox', { name: '予定を検索' }).fill(keyword)
  await form.getByRole('button', { name: '検索', exact: true }).click()
  return page.getByRole('complementary')
}

async function expectResultCount(
  panel: Locator,
  keyword: string,
  count: number,
): Promise<void> {
  await expect(
    panel.getByRole('heading', {
      name: `「${keyword}」の検索結果（${count}件）`,
      exact: true,
    }),
  ).toBeVisible()
}

/** 検索結果の「今後の予定」または「過去の予定」に並ぶ予定 */
function resultItems(
  panel: Locator,
  section: '今後の予定' | '過去の予定',
): Locator {
  return panel
    .getByRole('region', { name: section, exact: true })
    .getByRole('listitem')
}

// 期待する日時は FIXED_NOW（2030-06-12 水曜）を基準にした値
test.describe('予定検索', () => {
  test('タイトルの一部で検索すると、過去の予定が日時とともに表示される', async ({
    page,
    user,
    signIn,
  }) => {
    await user.api.createEvent({
      title: 'プロジェクト振り返り会',
      ...eventTimeOn(-14),
    })
    await user.api.createEvent({
      title: 'プロジェクト定例',
      ...eventTimeOn(-14),
    })

    await signIn(user)
    const panel = await searchEvents(page, '振り返り')

    await expectResultCount(panel, '振り返り', 1)
    await expect(resultItems(panel, '過去の予定')).toHaveText([
      'プロジェクト振り返り会2030/5/29(水) 14:00〜15:00',
    ])
  })

  test('今日以降の最も近い予定が先頭に表示され、過去の予定はその後に並ぶ', async ({
    page,
    user,
    signIn,
  }) => {
    // 作成順のまま並べても期待する順にならないようにする
    await user.api.createEvent({
      title: 'アクメ社 契約更新',
      ...eventTimeOn(30),
    })
    await user.api.createEvent({
      title: 'アクメ社 初回訪問',
      ...eventTimeOn(-30),
    })
    // FIXED_NOW の10時より前に始まる予定も、今日の予定なので今後の予定に入る
    await user.api.createEvent({
      title: 'アクメ社 朝の商談',
      startAt: atFixedDay({ hour: 8 }),
      endAt: atFixedDay({ hour: 9 }),
    })
    await user.api.createEvent({
      title: 'アクメ社 見積もり説明',
      ...eventTimeOn(-1),
    })

    await signIn(user)
    const panel = await searchEvents(page, 'アクメ社')

    await expectResultCount(panel, 'アクメ社', 4)
    await expect(resultItems(panel, '今後の予定')).toHaveText([
      'アクメ社 朝の商談2030/6/12(水) 08:00〜09:00',
      'アクメ社 契約更新2030/7/12(金) 14:00〜15:00',
    ])
    await expect(resultItems(panel, '過去の予定')).toHaveText([
      'アクメ社 見積もり説明2030/6/11(火) 14:00〜15:00',
      'アクメ社 初回訪問2030/5/13(月) 14:00〜15:00',
    ])
    await expect(panel.getByRole('listitem').first()).toContainText(
      'アクメ社 朝の商談',
    )
  })

  test('タグ名で検索すると、タイトルにキーワードを含まない予定も表示される', async ({
    page,
    user,
    signIn,
  }) => {
    const tag = await user.api.createTag({ name: '商談', color: 'blue' })
    const otherTag = await user.api.createTag({ name: '社内', color: 'green' })
    await user.api.createEvent({
      title: 'アクメ社 訪問',
      ...eventTimeOn(NEXT_DAY_OFFSET),
      tagIds: [tag.id],
    })
    await user.api.createEvent({
      title: 'チームの定例',
      ...eventTimeOn(NEXT_DAY_OFFSET),
      tagIds: [otherTag.id],
    })

    await signIn(user)
    const panel = await searchEvents(page, '商談')

    await expectResultCount(panel, '商談', 1)
    await expect(resultItems(panel, '今後の予定')).toHaveText([
      'アクメ社 訪問2030/6/13(木) 14:00〜15:00',
    ])
  })

  test('繰り返し予定は1件だけ表示され、次回の日時が表示される', async ({
    page,
    user,
    signIn,
  }) => {
    // 隔週の回は 5/22・6/5・6/19・7/3。初回でも最終回でもない 6/19 が次回になる
    await user.api.createEvent({
      title: '隔週の1on1',
      ...eventTimeOn(-21),
      recurrence: {
        pattern: { type: 'biweekly' },
        end: { type: 'count', count: 4 },
        timezone: TIMEZONE_ID,
      },
    })

    await signIn(user)
    const panel = await searchEvents(page, '1on1')

    await expectResultCount(panel, '1on1', 1)
    const items = resultItems(panel, '今後の予定')
    await expect(items).toHaveText(['隔週の1on12030/6/19(水) 14:00〜15:00'])
    await expect(items.getByRole('img', { name: '繰り返し予定' })).toBeVisible()
  })

  test('共有から追加した予定が、タイトルの検索で表示される', async ({
    page,
    user: owner,
    createUser,
    signIn,
  }) => {
    const shared = await owner.api.createEvent({
      title: 'チームMTG',
      ...eventTimeOn(NEXT_DAY_OFFSET),
    })
    const sharePath = await owner.api.createShare(shared.id)
    // 共有していない予定は、同じキーワードに合っても他のユーザーには表示されない
    await owner.api.createEvent({
      title: 'チームMTGの準備',
      ...eventTimeOn(NEXT_DAY_OFFSET),
    })
    const viewer = await createUser()
    await viewer.api.subscribe(sharePath)

    await signIn(viewer)
    const panel = await searchEvents(page, 'チームMTG')

    await expectResultCount(panel, 'チームMTG', 1)
    await expect(resultItems(panel, '今後の予定')).toHaveText([
      'チームMTG2030/6/13(木) 14:00〜15:00',
    ])
  })

  test('検索結果から詳細を開いて「この日を表示」を押すと、タグの絞り込みが解除され、その日を含む週ビューが表示される', async ({
    page,
    user,
    signIn,
  }) => {
    const dayOffset = 30
    const start: FixedDayTime = { dayOffset, hour: 14 }
    const tag = await user.api.createTag({ name: '重要', color: 'red' })
    await user.api.createEvent({
      title: 'アクメ社 商談',
      ...eventTimeOn(dayOffset),
      tagIds: [tag.id],
    })
    await user.api.createEvent({
      title: '商談前の打ち合わせ',
      startAt: atFixedDay({ dayOffset, hour: 11 }),
      endAt: atFixedDay({ dayOffset, hour: 12 }),
    })

    await signIn(user)
    const calendar = page.getByRole('table')
    await expect(page.getByText('2030年6月', { exact: true })).toBeVisible()

    await page.getByRole('button', { name: '絞り込み', exact: true }).click()
    await page
      .locator('[data-slot="popover-content"]')
      .getByRole('button', { name: '重要', exact: true })
      .click()
    const activeFilter = page.getByRole('button', {
      name: '絞り込み: 重要',
      exact: true,
    })
    await expect(activeFilter).toBeVisible()

    const panel = await searchEvents(page, 'アクメ社')
    await panel.getByRole('button', { name: 'アクメ社 商談' }).click()

    const detail = page.getByRole('dialog', { name: 'アクメ社 商談' })
    await expect(detail.getByText(fixedDayLabel(start))).toBeVisible()
    await detail
      .getByRole('button', { name: 'この日を表示', exact: true })
      .click()

    await expect(detail).toBeHidden()
    await expect(
      page.getByText('2030年7月7日〜13日', { exact: true }),
    ).toBeVisible()
    await expect(calendar.getByText('アクメ社 商談')).toBeVisible()
    // 前後の予定を確認できるよう、絞り込んでいたタグが付いていない予定も表示される
    await expect(activeFilter).toBeHidden()
    await expect(calendar.getByText('商談前の打ち合わせ')).toBeVisible()
    // 続けて別の結果を選べるよう、検索結果は開いたまま残る
    await expectResultCount(panel, 'アクメ社', 1)
  })

  test('キーワードに合う予定がないと、一致する予定がないことが表示される', async ({
    page,
    user,
    signIn,
  }) => {
    await user.api.createEvent({
      title: 'チームの定例',
      ...eventTimeOn(NEXT_DAY_OFFSET),
    })

    await signIn(user)
    const panel = await searchEvents(page, '振り返り')

    await expectResultCount(panel, '振り返り', 0)
    await expect(
      panel.getByText('「振り返り」に一致する予定はありません', {
        exact: true,
      }),
    ).toBeVisible()
  })
})
