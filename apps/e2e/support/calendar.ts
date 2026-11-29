import { expect, type Locator, type Page } from '@playwright/test'
import { fixedDayDateString } from './clock'

// FIXED_NOW（2030-06-12 水曜）を含む週の期間表示。週は日曜始まり
export const WEEK_OF_FIXED_DAY = '2030年6月9日〜15日'

/** 週ビューに切り替え、FIXED_NOW を含む週を表示する */
export async function openWeekViewOfFixedDay(page: Page): Promise<void> {
  await page.getByRole('tab', { name: '週', exact: true }).click()
  await expect(page.getByText(WEEK_OF_FIXED_DAY, { exact: true })).toBeVisible()
}

/**
 * 月ビューで、FIXED_NOW の日付からの日数を指定した日のセルを返す。
 * 週ビューは終日枠と時間枠に同じ data-date のセルがあり1つに絞れないため、月ビューで使う。
 * FullCalendar は画面表示では日付セルを td ではなく role="cell" の div で描画する
 */
export function monthDayCell(page: Page, dayOffset: number): Locator {
  return page
    .getByRole('table')
    .locator(`[role="cell"][data-date="${fixedDayDateString(dayOffset)}"]`)
}
