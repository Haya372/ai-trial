import { expect, type Page } from '@playwright/test'
import { MOCK_IDP_PORT } from './ports'

export type IdpAccount = {
  email: string
  /** 省略時は表示名を空欄にし、IDトークンに `name` を含めない */
  name?: string
  /** 省略時は mock IdP の初期値（確認済み）のまま送る */
  emailVerified?: boolean
}

const MOCK_IDP_ORIGIN = `http://localhost:${MOCK_IDP_PORT}`

/** ログイン画面を開いて「SSOでログイン」をクリックし、mock IdP のログイン画面へ移動する */
export async function startSSOLogin(page: Page): Promise<void> {
  await page.goto('/login')
  await page.getByRole('button', { name: 'SSOでログイン' }).click()
  await page.waitForURL(
    (url) => url.origin === MOCK_IDP_ORIGIN && url.pathname === '/authorize',
  )
}

/** mock IdP のログイン画面で入力した値をクレームにして、Webアプリの `/sso/callback` へ戻る */
export async function loginAtMockIdp(
  page: Page,
  { email, name, emailVerified = true }: IdpAccount,
): Promise<void> {
  await page.getByLabel('メールアドレス', { exact: true }).fill(email)
  if (name !== undefined) {
    await page.getByLabel('表示名').fill(name)
  }
  await page.getByLabel('メールアドレス確認済み').setChecked(emailVerified)
  await page.getByRole('button', { name: 'ログイン' }).click()
  await expect(page).not.toHaveURL(new RegExp(`^${MOCK_IDP_ORIGIN}`))
}

/** mock IdP でキャンセルし、`error=access_denied` 付きで `/sso/callback` へ戻る */
export async function cancelAtMockIdp(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'キャンセル' }).click()
  await expect(page).not.toHaveURL(new RegExp(`^${MOCK_IDP_ORIGIN}`))
}

/** 未ログインの状態から SSO でログインする（登録・連携済みでのログインのどちらにも使う） */
export async function signInWithSSO(
  page: Page,
  account: IdpAccount,
): Promise<void> {
  await startSSOLogin(page)
  await loginAtMockIdp(page, account)
}
