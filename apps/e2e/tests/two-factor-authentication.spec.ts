import type { Page } from '@playwright/test'
import { expect, type TestUser, test } from '../fixtures'
import { openAccountSettings, reauthWithPassword } from '../support/account'
import { submitLogin } from '../support/auth'
import { getGetMeUrl } from '../support/generated/api'
import { readTwoFactorEnabledAt } from '../support/mail'
import { signInWithSSO } from '../support/sso'
import { Authenticator } from '../support/totp'

const CODE_MISMATCH_MESSAGE = 'コードが正しくありません'
// Crockford の Base32 の小文字（i・l・o・u を除く）10文字を、5文字ごとに `-` で区切る（SPEC-016「リカバリーコード」）
const RECOVERY_CODE_FORMAT = /^[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}$/

type EnabledTwoFactor = {
  authenticator: Authenticator
  /** 有効化のときに表示された10個のリカバリーコード（`xxxxx-xxxxx`） */
  recoveryCodes: string[]
}

/** 「リカバリーコードを控えてください」に表示されたコードを読み、「閉じる」で閉じる */
async function readAndCloseRecoveryCodes(page: Page): Promise<string[]> {
  const dialog = page.getByRole('dialog', {
    name: 'リカバリーコードを控えてください',
  })
  const items = dialog.getByRole('listitem')
  await expect(items).toHaveCount(10)
  const codes = (await items.allTextContents()).map((code) => code.trim())
  await dialog.getByRole('button', { name: '閉じる' }).click()
  await expect(dialog).toBeHidden()
  return codes
}

/** ログイン済みの page でアカウント設定画面を開き、本人確認を経て2要素認証を有効にし、リカバリーコードの表示を閉じる */
async function enableTwoFactor(
  page: Page,
  user: TestUser,
): Promise<EnabledTwoFactor> {
  await openAccountSettings(page)
  await page.getByRole('button', { name: '2要素認証を有効にする' }).click()
  // ログインでは本人確認済みにならないため、本人確認ダイアログは必ず開く（SPEC-014）
  await reauthWithPassword(page, user.password)

  const dialog = page.getByRole('dialog', { name: '2要素認証を有効にする' })
  const secret = dialog.locator('code')
  await expect(secret).toBeVisible()
  const authenticator = new Authenticator((await secret.textContent()) ?? '')
  await dialog.getByLabel('認証コード').fill(await authenticator.nextCode())
  await dialog.getByRole('button', { name: '有効にする' }).click()

  const recoveryCodes = await readAndCloseRecoveryCodes(page)
  return { authenticator, recoveryCodes }
}

/** 未ログインの状態にしてログイン画面からパスワードでログインし、認証コード入力画面が表示されるまで待つ */
async function loginUntilTwoFactor(page: Page, user: TestUser): Promise<void> {
  await page.context().clearCookies()
  await page.goto('/login')
  const res = await submitLogin(page, user.email, user.password)
  expect(res.status()).toBe(200)
  await expect(page).toHaveURL('/login/two-factor')
  await expect(
    page.getByRole('heading', { name: '認証コードの入力' }),
  ).toBeVisible()
}

/** 認証コード入力画面で「リカバリーコードを使う」に切り替えてリカバリーコードを送信する */
async function submitRecoveryCode(page: Page, code: string): Promise<void> {
  await page.getByRole('button', { name: 'リカバリーコードを使う' }).click()
  await page.getByLabel('リカバリーコード').fill(code)
  await page.getByRole('button', { name: 'ログイン', exact: true }).click()
}

/** アカウント設定画面の「リカバリーコードを再発行」から再発行し、表示された新しいリカバリーコードを返す */
async function reissueRecoveryCodes(
  page: Page,
  user: TestUser,
  code: string,
): Promise<string[]> {
  await page.getByRole('button', { name: 'リカバリーコードを再発行' }).click()
  const dialog = page.getByRole('dialog', { name: 'リカバリーコードを再発行' })
  await dialog.getByLabel('パスワード').fill(user.password)
  await dialog.getByLabel('認証アプリのコード').fill(code)
  await dialog.getByRole('button', { name: '再発行する' }).click()
  return readAndCloseRecoveryCodes(page)
}

test.describe('2要素認証', () => {
  test('アカウント設定で2要素認証を有効にすると、リカバリーコードが表示され、通知メールの送信が要求される', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)

    const { recoveryCodes } = await enableTwoFactor(page, user)

    for (const code of recoveryCodes) {
      expect(code).toMatch(RECOVERY_CODE_FORMAT)
    }
    expect(new Set(recoveryCodes).size).toBe(10)
    // 有効化日時はサーバーの実時刻で決まり、page.clock の固定日とは一致しないため、形式だけを確かめる
    await expect(
      page.getByText(/^有効（\d{4}年\d{1,2}月\d{1,2}日に有効化）$/),
    ).toBeVisible()
    await expect(page.getByText('未使用のリカバリーコード: 10個')).toBeVisible()
    await expect(
      page.getByRole('button', { name: 'リカバリーコードを再発行' }),
    ).toBeVisible()
    await expect(
      page.getByRole('button', { name: '2要素認証を無効にする' }),
    ).toBeVisible()
    // バックエンドが日本時間の `2006-01-02 15:04 MST` 形式で差し込む（usecase/twofactor/enable.go）
    expect(await readTwoFactorEnabledAt(user.email)).toMatch(
      /^\d{4}-\d{2}-\d{2} \d{2}:\d{2} JST$/,
    )
  })

  test('2要素認証が有効なユーザーは、パスワードの後に認証アプリのコードを入力してログインし、コードを入力するまでカレンダーを使えない', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)
    const { authenticator } = await enableTwoFactor(page, user)

    await loginUntilTwoFactor(page, user)

    // `/` を開くと認証コード入力画面から離れてしまうため、画面ではなく API で確かめる
    expect((await page.request.get(getGetMeUrl())).status()).toBe(401)

    await page.getByLabel('認証コード').fill(await authenticator.nextCode())
    await page.getByRole('button', { name: 'ログイン', exact: true }).click()

    await expect(page).toHaveURL('/')
    await expect(page.getByRole('table')).toBeVisible()
    await expect(
      page.getByText('リカバリーコードでログインしました'),
    ).toHaveCount(0)
  })

  test('リカバリーコードでログインでき、同じリカバリーコードは再び使えない', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)
    const { recoveryCodes } = await enableTwoFactor(page, user)
    const [code] = recoveryCodes

    await test.step('リカバリーコードでログインすると、残りの個数が表示される', async () => {
      await loginUntilTwoFactor(page, user)
      await submitRecoveryCode(page, code)

      await expect(page).toHaveURL('/')
      await expect(
        page.getByText(
          'リカバリーコードでログインしました。未使用のリカバリーコードは残り9個です。',
        ),
      ).toBeVisible()
    })

    await test.step('使用済みのリカバリーコードではログインできない', async () => {
      await loginUntilTwoFactor(page, user)
      await submitRecoveryCode(page, code)

      await expect(page.getByText(CODE_MISMATCH_MESSAGE)).toBeVisible()
      await expect(page).toHaveURL('/login/two-factor')
    })
  })

  test('リカバリーコードを再発行すると古いコードは使えなくなり、2要素認証を無効にするとパスワードだけでログインできる', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)
    const { authenticator, recoveryCodes: oldCodes } = await enableTwoFactor(
      page,
      user,
    )

    const newCodes = await reissueRecoveryCodes(
      page,
      user,
      await authenticator.nextCode(),
    )
    expect(newCodes).toHaveLength(10)
    expect(newCodes).not.toContain(oldCodes[0])
    await expect(page.getByText('未使用のリカバリーコード: 10個')).toBeVisible()

    await test.step('再発行前のリカバリーコードではログインできず、新しいコードではログインできる', async () => {
      await loginUntilTwoFactor(page, user)
      await submitRecoveryCode(page, oldCodes[0])
      await expect(page.getByText(CODE_MISMATCH_MESSAGE)).toBeVisible()
      await expect(page).toHaveURL('/login/two-factor')

      await page.getByLabel('リカバリーコード').fill(newCodes[0])
      await page.getByRole('button', { name: 'ログイン', exact: true }).click()
      await expect(page).toHaveURL('/')
    })

    await test.step('2要素認証を無効にする', async () => {
      await openAccountSettings(page)
      await page.getByRole('button', { name: '2要素認証を無効にする' }).click()
      const dialog = page.getByRole('dialog', {
        name: '2要素認証を無効にしますか？',
      })
      await dialog.getByLabel('パスワード').fill(user.password)
      // 認証アプリのコードは時間ステップごとに1回しか使えないため、残りのリカバリーコードで無効にする
      await dialog
        .getByLabel('認証アプリのコード、またはリカバリーコード')
        .fill(newCodes[1])
      await dialog.getByRole('button', { name: '無効にする' }).click()

      await expect(dialog).toBeHidden()
      await expect(page.getByText('2要素認証を無効にしました')).toBeVisible()
      await expect(
        page.getByRole('button', { name: '2要素認証を有効にする' }),
      ).toBeVisible()
    })

    await test.step('パスワードだけでログインできる', async () => {
      await page.context().clearCookies()
      await page.goto('/login')
      const res = await submitLogin(page, user.email, user.password)
      expect(res.status()).toBe(200)
      await expect(page).toHaveURL('/')
    })
  })

  test('2要素認証が有効なアカウントにIdPを連携するときは、パスワードに加えて認証アプリのコードを求められる', async ({
    page,
    user,
    signIn,
  }) => {
    await signIn(user)
    const { authenticator } = await enableTwoFactor(page, user)
    await page.context().clearCookies()

    await signInWithSSO(page, { email: user.email })

    await expect(page).toHaveURL('/sso/link')
    await expect(
      page.getByText(
        '2要素認証が有効です。認証アプリに表示されている6桁のコードも入力してください。',
      ),
    ).toBeVisible()
    await page.getByLabel('パスワード').fill(user.password)
    await page.getByLabel('認証コード').fill(await authenticator.nextCode())
    await page.getByRole('button', { name: '連携してログイン' }).click()

    await expect(page).toHaveURL('/')
  })
})
