import { randomUUID } from 'node:crypto'
import { expect, test } from '../fixtures'
import { expectStatus, UserApi } from '../support/api'
import { submitLogin } from '../support/auth'
import { atFixedDay, nextDayAt } from '../support/clock'
import {
  getGetMeUrl,
  getSignupUrl,
  type SignupRequest,
  type UserResponse,
} from '../support/generated/api'
import {
  cancelAtMockIdp,
  loginAtMockIdp,
  signInWithSSO,
  startSSOLogin,
} from '../support/sso'

const LOGIN_FAILED_MESSAGE =
  'メールアドレスまたはパスワードが正しくありません。SSOで登録した場合は「SSOでログイン」をお使いください。'
const EMAIL_UNVERIFIED_MESSAGE =
  'IdPでメールアドレスが確認されていないため、SSOでログインできません。'

// 認可リクエストの作成は同一IPから10分間に30回までのため（SPEC-012）、
// ローカルで reuseExistingServer のまま短時間に何度も再実行すると上限に達しうる

const newEmail = () => `e2e-sso-${randomUUID()}@example.com`

test.describe('SSOログイン', () => {
  test('未登録のメールアドレスでSSOログインすると、アカウントが作成されてカレンダーが表示される', async ({
    page,
  }) => {
    const email = newEmail()

    await signInWithSSO(page, { email, name: 'SSO さくら' })

    await expect(page).toHaveURL('/')
    await expect(page.getByRole('table')).toBeVisible()
    const me = await page.request.get(getGetMeUrl())
    await expectStatus(me, 200)
    const body: UserResponse = await me.json()
    expect(body.email).toBe(email)
    expect(body.displayName).toBe('SSO さくら')
  })

  test('連携済みのアカウントでSSOログインすると、同じアカウントのカレンダーが表示される', async ({
    page,
  }) => {
    const email = newEmail()
    await signInWithSSO(page, { email })
    await expect(page).toHaveURL('/')
    // 2回目のログインで同じアカウントに入ったことを、1回目に登録した予定で確かめる
    await new UserApi(page.request).createEvent({
      title: 'SSOアカウントの予定',
      startAt: atFixedDay(nextDayAt(14)),
      endAt: atFixedDay(nextDayAt(15)),
    })
    await page.context().clearCookies()

    await signInWithSSO(page, { email })

    await expect(page).toHaveURL('/')
    await expect(
      page.getByRole('table').getByText('SSOアカウントの予定'),
    ).toBeVisible()
  })

  test('登録済みのメールアドレスでSSOログインすると連携画面が表示され、パスワードを入力すると連携されて既存の予定が表示される', async ({
    page,
    user,
  }) => {
    await user.api.createEvent({
      title: '連携前からある予定',
      startAt: atFixedDay(nextDayAt(14)),
      endAt: atFixedDay(nextDayAt(15)),
    })

    await signInWithSSO(page, { email: user.email })

    await expect(page).toHaveURL('/sso/link')
    await expect(
      page.getByRole('heading', { name: '既存のアカウントと連携' }),
    ).toBeVisible()
    await expect(
      page.getByText(`${user.email} のアカウントがすでに登録されています。`, {
        exact: false,
      }),
    ).toBeVisible()
    await page.getByLabel('パスワード').fill(user.password)
    await page.getByRole('button', { name: '連携してログイン' }).click()

    await expect(page).toHaveURL('/')
    await expect(
      page.getByRole('table').getByText('連携前からある予定'),
    ).toBeVisible()
  })

  test('連携済みのアカウントは、SSOとメールアドレス + パスワードのどちらでもログインできる', async ({
    page,
    user,
  }) => {
    await signInWithSSO(page, { email: user.email })
    await page.getByLabel('パスワード').fill(user.password)
    await page.getByRole('button', { name: '連携してログイン' }).click()
    await expect(page).toHaveURL('/')

    await test.step('SSOでログインすると、連携画面を経ずにカレンダーが表示される', async () => {
      await page.context().clearCookies()
      await signInWithSSO(page, { email: user.email })
      await expect(page).toHaveURL('/')
    })

    await test.step('メールアドレス + パスワードでログインできる', async () => {
      await page.context().clearCookies()
      await page.goto('/login')
      const res = await submitLogin(page, user.email, user.password)
      expect(res.status()).toBe(200)
      await expect(page).toHaveURL('/')
    })
  })

  test('SSOで作成したアカウントにメールアドレス + パスワードでログインすると、SSOの案内を含むエラーが表示される', async ({
    page,
  }) => {
    const email = newEmail()
    await signInWithSSO(page, { email })
    await expect(page).toHaveURL('/')
    await page.context().clearCookies()

    await page.goto('/login')
    const res = await submitLogin(page, email, 'Passw0rd!1234')

    expect(res.status()).toBe(401)
    await expect(page.getByText(LOGIN_FAILED_MESSAGE)).toBeVisible()
    await expect(page).toHaveURL('/login')
  })

  test('IdPでキャンセルすると、エラーを表示せずにログイン画面に戻る', async ({
    page,
  }) => {
    await startSSOLogin(page)

    await cancelAtMockIdp(page)

    await expect(page).toHaveURL('/login')
    await expect(
      page.getByRole('button', { name: 'SSOでログイン' }),
    ).toBeEnabled()
    await expect(page.getByRole('alert')).toHaveCount(0)
  })

  test('メールアドレス未確認のIdPアカウントは受け付けず、アカウントを作成しない', async ({
    page,
  }) => {
    const email = newEmail()
    await startSSOLogin(page)

    await loginAtMockIdp(page, { email, emailVerified: false })

    await expect(page).toHaveURL('/login')
    await expect(page.getByText(EMAIL_UNVERIFIED_MESSAGE)).toBeVisible()
    // 同じメールアドレスでサインアップできることで、SSOでアカウントが作られていないことを確かめる
    const data: SignupRequest = {
      email,
      password: 'Passw0rd!1234',
      displayName: 'E2E User',
    }
    await expectStatus(await page.request.post(getSignupUrl(), { data }), 201)
  })
})
