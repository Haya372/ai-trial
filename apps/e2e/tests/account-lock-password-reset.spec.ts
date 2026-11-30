import type { Page, Response } from '@playwright/test'
import { expect, test } from '../fixtures'
import { getLoginUrl } from '../support/generated/api'
import { readPasswordResetPath } from '../support/mail'

const NEW_PASSWORD = 'NewPassw0rd!5678'
const WRONG_PASSWORD = 'Wr0ngPassword!'
const LOCK_THRESHOLD = 5
const LOGIN_FAILED_MESSAGE = 'メールアドレスまたはパスワードが正しくありません'

/** ログイン画面でメールアドレスとパスワードを送信し、POST /api/auth/login の応答を返す */
async function submitLogin(
  page: Page,
  email: string,
  password: string,
): Promise<Response> {
  // 失敗のトーストは同じ文言が積み重なり、何回目の失敗かを画面で区別できないため、応答を待って1回ずつ送る
  const response = page.waitForResponse(
    (res) =>
      res.url().endsWith(getLoginUrl()) && res.request().method() === 'POST',
  )
  await page.getByLabel('メールアドレス').fill(email)
  await page.getByLabel('パスワード').fill(password)
  await page.getByRole('button', { name: 'ログイン' }).click()
  return response
}

/** 誤ったパスワードでロックがかかるまでログインし、ロック前の通常のログイン失敗のレスポンスボディを返す */
async function lockAccount(page: Page, email: string): Promise<unknown> {
  const firstFailure = await submitLogin(page, email, WRONG_PASSWORD)
  expect(firstFailure.status()).toBe(401)
  // ブラウザが保持するレスポンスボディは後続のリクエストで破棄されうるため、受け取った直後に読む
  const firstFailureBody: unknown = await firstFailure.json()
  for (let i = 1; i < LOCK_THRESHOLD; i++) {
    const res = await submitLogin(page, email, WRONG_PASSWORD)
    expect(res.status()).toBe(401)
  }
  return firstFailureBody
}

/** 表示中のトーストをすべて閉じる。sonner の既定の表示時間（4秒）と閉じるアニメーションより長く時計を進める */
async function dismissToasts(page: Page): Promise<void> {
  await page.clock.runFor(5_000)
}

/** ログイン画面から再設定を申請し、再設定リンクを開いて新しいパスワードを設定する */
async function resetPasswordFromLoginPage(
  page: Page,
  email: string,
  newPassword: string,
): Promise<void> {
  await page.goto('/login')
  await page.getByRole('link', { name: 'パスワードを忘れた方' }).click()
  await expect(page).toHaveURL('/password-reset/request')

  await page.getByLabel('メールアドレス').fill(email)
  await page.getByRole('button', { name: '送信' }).click()
  // 申請 API は応答までに送信待ちの行を作るため、完了表示の後なら再設定リンクを読める
  await expect(
    page.getByText(
      '登録済みのメールアドレスであれば、パスワード再設定用のメールを送信しました',
    ),
  ).toBeVisible()

  await page.goto(await readPasswordResetPath(email))
  await page.getByLabel('新しいパスワード').fill(newPassword)
  await page.getByRole('button', { name: '再設定する' }).click()

  await expect(page.getByText('パスワードを再設定しました')).toBeVisible()
  await expect(page).toHaveURL('/login')
}

test.describe('アカウントロック・パスワード再設定', () => {
  test('パスワードを再設定すると、新しいパスワードでログインでき、古いパスワードではログインできない', async ({
    page,
    user,
  }) => {
    await resetPasswordFromLoginPage(page, user.email, NEW_PASSWORD)

    // 新しいパスワードでのログイン成功は失敗回数を戻すため、先に古いパスワードを試す
    const oldPasswordRes = await submitLogin(page, user.email, user.password)
    expect(oldPasswordRes.status()).toBe(401)
    await expect(page.getByText(LOGIN_FAILED_MESSAGE).first()).toBeVisible()
    await expect(page).toHaveURL('/login')

    const newPasswordRes = await submitLogin(page, user.email, NEW_PASSWORD)
    expect(newPasswordRes.status()).toBe(200)
    await expect(page).toHaveURL('/')
  })

  test('5回続けてパスワードを間違えると、正しいパスワードでもログインできず、表示は通常のログイン失敗と同じ', async ({
    page,
    user,
  }) => {
    await page.goto('/login')
    const firstFailureBody = await lockAccount(page, user.email)
    // ロック前の失敗のトーストが残っていると、ロック中の試行で表示されたかを区別できないため、先に閉じる
    await dismissToasts(page)
    await expect(page.getByText(LOGIN_FAILED_MESSAGE)).toHaveCount(0)

    const lockedRes = await submitLogin(page, user.email, user.password)
    expect(lockedRes.status()).toBe(401)
    expect(await lockedRes.json()).toEqual(firstFailureBody)
    await expect(page.getByText(LOGIN_FAILED_MESSAGE)).toBeVisible()
    await expect(page).toHaveURL('/login')
  })

  test('ロック中にパスワードを再設定すると、新しいパスワードでログインできる', async ({
    page,
    user,
  }) => {
    await page.goto('/login')
    await lockAccount(page, user.email)
    // 再設定前にロックがかかっていることを前提として固定する
    const lockedRes = await submitLogin(page, user.email, user.password)
    expect(lockedRes.status()).toBe(401)

    await resetPasswordFromLoginPage(page, user.email, NEW_PASSWORD)

    const res = await submitLogin(page, user.email, NEW_PASSWORD)
    expect(res.status()).toBe(200)
    await expect(page).toHaveURL('/')
  })
})
