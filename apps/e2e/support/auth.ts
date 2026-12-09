import type { Page, Response } from '@playwright/test'
import { getLoginUrl } from './generated/api'

/** ログイン画面でメールアドレスとパスワードを送信し、POST /api/auth/login の応答を返す */
export async function submitLogin(
  page: Page,
  email: string,
  password: string,
): Promise<Response> {
  // 失敗のトーストは同じ文言が積み重なり、何回目の失敗かを画面で区別できないため、呼び出し側が応答を待って1回ずつ送れるようにする
  const response = page.waitForResponse(
    (res) =>
      res.url().endsWith(getLoginUrl()) && res.request().method() === 'POST',
  )
  await page.getByLabel('メールアドレス').fill(email)
  await page.getByLabel('パスワード').fill(password)
  // 「SSOでログイン」ボタンにも部分一致しないよう、完全一致で探す
  await page.getByRole('button', { name: 'ログイン', exact: true }).click()
  return response
}
