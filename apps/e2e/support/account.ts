import { expect, type Page } from '@playwright/test'

/** カレンダー画面のヘッダーからアカウント設定画面を開く */
export async function openAccountSettings(page: Page): Promise<void> {
  await page.getByRole('link', { name: 'アカウント設定' }).click()
  await expect(page).toHaveURL('/settings/account')
  await expect(
    page.getByRole('heading', { name: 'アカウント設定' }),
  ).toBeVisible()
}

/** 「本人確認」ダイアログで現在のパスワードを入力して本人確認する */
export async function reauthWithPassword(
  page: Page,
  password: string,
): Promise<void> {
  const dialog = page.getByRole('dialog', { name: '本人確認' })
  await dialog.getByLabel('パスワード').fill(password)
  await dialog.getByRole('button', { name: '確認' }).click()
  await expect(dialog).toBeHidden()
}
