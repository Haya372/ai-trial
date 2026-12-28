import type { Page } from '@playwright/test'
import { expect, type TestUser, test } from '../fixtures'
import { submitLogin } from '../support/auth'
import { atFixedDay, fixedDayDateString, TIMEZONE_ID } from '../support/clock'
import type { CreateFreeBusyLinkRequest } from '../support/generated/api'

// FIXED_NOW（水曜日）の翌週の月・火・水。ダイアログの期間の初期値（翌週）と同じ週にする
const MONDAY = 5
const TUESDAY = 6
const WEDNESDAY = 7

/** 月曜日の 9:00〜12:00 だけを見せるリンクを API で発行し、`/free-busy/{token}` 形式のパスを返す */
function issueMondayMorningLink(
  owner: TestUser,
  input: Partial<CreateFreeBusyLinkRequest> = {},
): Promise<string> {
  return owner.api.issueFreeBusyLink({
    startDate: fixedDayDateString(MONDAY),
    endDate: fixedDayDateString(MONDAY),
    weekdays: [1],
    startMinute: 9 * 60,
    endMinute: 12 * 60,
    timezone: TIMEZONE_ID,
    expiresAt: atFixedDay({ dayOffset: MONDAY + 1, hour: 0 }),
    ...input,
  })
}

/** カレンダー画面のヘッダーから空き時間の共有画面を開く */
async function openFreeBusyLinksPage(page: Page): Promise<void> {
  await page.getByRole('link', { name: '空き時間の共有', exact: true }).click()
  await expect(page).toHaveURL('/free-busy-links')
}

/** 閲覧画面の日ごとの一覧。トーストの表示領域も region のため、main の中に絞る */
function dayRegions(page: Page) {
  return page.getByRole('main').getByRole('region')
}

/** 閲覧画面の、見出しが `heading` の日に表示された枠（「{時間帯}{空き|埋まり}」） */
function slotsOf(page: Page, heading: string) {
  return dayRegions(page)
    .filter({ has: page.getByRole('heading', { name: heading }) })
    .getByRole('listitem')
}

test.describe('空き時間共有', () => {
  test('期間・曜日・時間帯を指定して発行したリンクを別のユーザーが開くと、予定がある時間帯が埋まりとして表示される', async ({
    page,
    user: owner,
    createUser,
    signIn,
  }) => {
    await owner.api.createEvent({
      title: '見せない予定',
      startAt: atFixedDay({ dayOffset: MONDAY, hour: 10 }),
      endAt: atFixedDay({ dayOffset: MONDAY, hour: 11 }),
      location: '見せない場所',
    })
    // 隣接する予定は1つの埋まりの枠にまとまる
    await owner.api.createEvent({
      title: '隣接する予定',
      startAt: atFixedDay({ dayOffset: MONDAY, hour: 11 }),
      endAt: atFixedDay({ dayOffset: MONDAY, hour: 11, minute: 30 }),
    })
    // 指定していない曜日の予定は表示されない
    await owner.api.createEvent({
      title: '火曜日の予定',
      startAt: atFixedDay({ dayOffset: TUESDAY, hour: 10 }),
      endAt: atFixedDay({ dayOffset: TUESDAY, hour: 11 }),
    })
    const viewer = await createUser()

    await signIn(owner)
    await openFreeBusyLinksPage(page)
    await page
      .getByRole('button', { name: 'リンクを発行', exact: true })
      .click()

    const dialog = page.getByRole('dialog')
    await expect(
      dialog.getByRole('heading', { name: '空き時間のリンクを発行' }),
    ).toBeVisible()
    await dialog.getByLabel('宛先メモ').fill('Aさん')
    await dialog.getByLabel('開始日').fill(fixedDayDateString(MONDAY))
    await dialog.getByLabel('終了日').fill(fixedDayDateString(WEDNESDAY))
    for (const weekday of ['火', '木', '金']) {
      await dialog.getByRole('checkbox', { name: weekday, exact: true }).click()
    }
    await dialog.getByRole('combobox', { name: '終了時刻' }).click()
    await page.getByRole('option', { name: '12:00', exact: true }).click()
    await dialog.getByRole('button', { name: '発行', exact: true }).click()

    await expect(
      dialog.getByRole('heading', { name: '空き時間のリンクを発行しました' }),
    ).toBeVisible()
    const urlInput = dialog.getByLabel('空き時間のリンクのURL')
    await expect(urlInput).toHaveValue(/\/free-busy\/[A-Za-z0-9_-]+$/)
    const url = await urlInput.inputValue()
    await dialog.getByRole('button', { name: '閉じる', exact: true }).click()

    const row = page.getByRole('listitem').filter({ hasText: 'Aさん' })
    await expect(row).toContainText('2030年6月17日〜2030年6月19日')
    await expect(row).toContainText('月・水 9:00〜12:00')

    // page.goto でアプリの認証状態が失われるため、閲覧者でログインしてセッション Cookie を持たせてから開く
    await signIn(viewer)
    await page.goto(url)

    await expect(
      page.getByRole('heading', { name: `${owner.displayName}さんの空き時間` }),
    ).toBeVisible()
    await expect(
      page.getByText(`時刻は${TIMEZONE_ID}で表示しています。`),
    ).toBeVisible()
    await expect(dayRegions(page)).toHaveCount(2)
    await expect(slotsOf(page, '6月17日（月）')).toHaveText([
      '9:00〜10:00空き',
      '10:00〜11:30埋まり',
      '11:30〜12:00空き',
    ])
    await expect(slotsOf(page, '6月19日（水）')).toHaveText(['9:00〜12:00空き'])
    for (const hidden of ['見せない予定', '見せない場所', '隣接する予定']) {
      await expect(page.getByText(hidden)).toHaveCount(0)
    }
  })

  test('未ログインでリンクを開くとログインを求められ、ログインするとそのリンクの空き時間が表示される', async ({
    anonymousPage: page,
    user: owner,
    createUser,
  }) => {
    await owner.api.createEvent({
      title: '会議',
      startAt: atFixedDay({ dayOffset: MONDAY, hour: 10 }),
      endAt: atFixedDay({ dayOffset: MONDAY, hour: 11 }),
    })
    const path = await issueMondayMorningLink(owner)
    const viewer = await createUser()

    await page.goto(path)
    await expect(page).toHaveURL(
      (url) =>
        url.pathname === '/login' && url.searchParams.get('redirect') === path,
    )

    await submitLogin(page, viewer.email, viewer.password)

    await expect(page).toHaveURL(path)
    await expect(
      page.getByRole('heading', { name: `${owner.displayName}さんの空き時間` }),
    ).toBeVisible()
    await expect(slotsOf(page, '6月17日（月）')).toHaveText([
      '9:00〜10:00空き',
      '10:00〜11:00埋まり',
      '11:00〜12:00空き',
    ])
  })

  test('発行者がリンクを無効にすると、そのリンクを開いたときに無効である旨が表示される', async ({
    page,
    user: owner,
    createUser,
    signIn,
  }) => {
    const revokedPath = await issueMondayMorningLink(owner, {
      recipientNote: 'Bさん',
    })
    await issueMondayMorningLink(owner, { recipientNote: 'Cさん' })
    const viewer = await createUser()

    await signIn(owner)
    await openFreeBusyLinksPage(page)
    await page
      .getByRole('button', { name: /^Bさん（.+）のリンクを無効にする$/ })
      .click()
    const confirm = page.getByRole('alertdialog', {
      name: 'このリンクを無効にしますか？',
    })
    await confirm
      .getByRole('button', { name: '無効にする', exact: true })
      .click()

    await expect(confirm).toBeHidden()
    await expect(page.getByText('リンクを無効にしました')).toBeVisible()
    await expect(page.getByText('Bさん', { exact: true })).toHaveCount(0)
    // 無効にしたリンク以外は一覧に残る
    await expect(page.getByText('Cさん', { exact: true })).toBeVisible()

    await signIn(viewer)
    await page.goto(revokedPath)

    await expect(
      page.getByRole('heading', { name: 'このリンクは無効です' }),
    ).toBeVisible()
    await expect(
      page.getByText(
        'リンクが無効にされたか、有効期限が過ぎています。発行した人に新しいリンクを依頼してください。',
      ),
    ).toBeVisible()
    await expect(dayRegions(page)).toHaveCount(0)
  })
})
