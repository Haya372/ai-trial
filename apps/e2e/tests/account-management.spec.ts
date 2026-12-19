import { randomUUID } from 'node:crypto'
import type { Page } from '@playwright/test'
import { expect, test } from '../fixtures'
import { submitLogin } from '../support/auth'
import { atFixedDay, nextDayAt } from '../support/clock'
import { getGetMeUrl } from '../support/generated/api'
import {
  readEmailChangeConfirmationUrl,
  readEmailChangeNotifiedAt,
} from '../support/mail'
import { loginAtMockIdp, signInWithSSO } from '../support/sso'

const NEW_PASSWORD = 'NewPassw0rd!5678'

const newEmail = (prefix: string) => `e2e-${prefix}-${randomUUID()}@example.com`

/** カレンダー画面のヘッダーからアカウント設定画面を開く */
async function openAccountSettings(page: Page): Promise<void> {
  await page.getByRole('link', { name: 'アカウント設定' }).click()
  await expect(page).toHaveURL('/settings/account')
  await expect(
    page.getByRole('heading', { name: 'アカウント設定' }),
  ).toBeVisible()
}

/** 「本人確認」ダイアログで現在のパスワードを入力して本人確認する */
async function reauthWithPassword(page: Page, password: string): Promise<void> {
  const dialog = page.getByRole('dialog', { name: '本人確認' })
  await dialog.getByLabel('パスワード').fill(password)
  await dialog.getByRole('button', { name: '確認' }).click()
  await expect(dialog).toBeHidden()
}

/** 「本人確認」ダイアログから mock IdP でログインし直し、アカウント設定画面に戻る */
async function reauthWithIdp(page: Page, email: string): Promise<void> {
  await page
    .getByRole('dialog', { name: '本人確認' })
    .getByRole('button', { name: 'IdPで本人確認' })
    .click()
  await loginAtMockIdp(page, { email })
  await expect(page).toHaveURL('/settings/account')
}

/** 「パスワードを設定」ダイアログで新しいパスワードを設定する */
async function setupPassword(page: Page, password: string): Promise<void> {
  const dialog = page.getByRole('dialog', { name: 'パスワードを設定' })
  await dialog.getByLabel('新しいパスワード').fill(password)
  await dialog.getByRole('button', { name: '設定する' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByText('パスワードを設定しました')).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'パスワードを変更' }),
  ).toBeVisible()
}

/** 未ログインの状態にしてログイン画面からログインし、POST /api/auth/login のステータスを返す */
async function loginFromScratch(
  page: Page,
  email: string,
  password: string,
): Promise<number> {
  await page.context().clearCookies()
  await page.goto('/login')
  return (await submitLogin(page, email, password)).status()
}

test.describe('アカウント管理', () => {
  test('パスワードを変更すると、新しいパスワードでだけログインでき、他の端末のセッションはログアウトされる', async ({
    page,
    user,
    signIn,
  }) => {
    // サインアップで作られた user.api のセッションを、操作しない他の端末として扱う
    expect(await user.api.meStatus()).toBe(200)
    await signIn(user)
    await openAccountSettings(page)

    await page.getByRole('button', { name: 'パスワードを変更' }).click()
    const dialog = page.getByRole('dialog', { name: 'パスワードを変更' })
    await dialog.getByLabel('現在のパスワード').fill(user.password)
    await dialog.getByLabel('新しいパスワード').fill(NEW_PASSWORD)
    await dialog.getByRole('button', { name: '変更する' }).click()

    await expect(dialog).toBeHidden()
    await expect(page.getByText('パスワードを変更しました')).toBeVisible()
    expect(await user.api.meStatus()).toBe(401)
    // パスワードの変更で削除するのは他の端末のセッションだけで、操作した端末はログインしたままにする（SPEC-014）
    expect((await page.request.get(getGetMeUrl())).status()).toBe(200)

    // 新しいパスワードでのログイン成功は失敗回数を戻すため、先に古いパスワードを試す
    expect(await loginFromScratch(page, user.email, user.password)).toBe(401)
    expect(await loginFromScratch(page, user.email, NEW_PASSWORD)).toBe(200)
    await expect(page).toHaveURL('/')
  })

  test('パスワードを持たないユーザーがIdPで本人確認してパスワードを設定すると、メールアドレス + パスワードでもログインできる', async ({
    page,
  }) => {
    const email = newEmail('sso')
    await signInWithSSO(page, { email })
    await expect(page).toHaveURL('/')
    await openAccountSettings(page)

    await page.getByRole('button', { name: 'パスワードを設定' }).click()
    await reauthWithIdp(page, email)
    await setupPassword(page, NEW_PASSWORD)

    expect(await loginFromScratch(page, email, NEW_PASSWORD)).toBe(200)
    await expect(page).toHaveURL('/')
  })

  test('メールアドレスを変更すると、確認リンクで確定した後は新しいアドレスでログインでき、変更前のアドレスに変更通知メールが届く', async ({
    page,
    anonymousPage,
    user,
    signIn,
  }) => {
    const changedEmail = newEmail('changed')
    await signIn(user)
    await openAccountSettings(page)

    await page.getByRole('button', { name: '変更', exact: true }).click()
    await reauthWithPassword(page, user.password)
    const dialog = page.getByRole('dialog', { name: 'メールアドレスを変更' })
    await dialog.getByLabel('新しいメールアドレス').fill(changedEmail)
    await dialog.getByRole('button', { name: '確認メールを送信' }).click()
    // 申請 API は応答までに送信待ちの行を作るため、完了表示の後なら確認リンクを読める
    await expect(
      dialog.getByText(`${changedEmail} に確認メールを送信しました。`, {
        exact: false,
      }),
    ).toBeVisible()

    // 確認リンクはログインしていない端末で開いても確定できる
    await anonymousPage.goto(await readEmailChangeConfirmationUrl(changedEmail))
    await expect(
      anonymousPage.getByRole('heading', { name: 'メールアドレスの変更' }),
    ).toBeVisible()
    await anonymousPage.getByRole('button', { name: '変更を確定する' }).click()
    await expect(
      anonymousPage.getByText(
        'メールアドレスを変更しました。次回のログインから新しいメールアドレスを使ってください。',
      ),
    ).toBeVisible()

    // 変更通知メールには変更した日時を日本時間で載せる（SPEC-014）
    expect(await readEmailChangeNotifiedAt(user.email)).toMatch(
      /^\d{4}-\d{2}-\d{2} \d{2}:\d{2} JST$/,
    )
    expect(await loginFromScratch(page, user.email, user.password)).toBe(401)
    expect(await loginFromScratch(page, changedEmail, user.password)).toBe(200)
    await expect(page).toHaveURL('/')
  })

  test('パスワードを持たないユーザーがIdP連携を解除しようとするとパスワードの設定を求められ、設定してから解除するとメールアドレスとパスワードでログインできる', async ({
    page,
  }) => {
    // 本人確認の有効期限はサーバーの実時間で返るため、ブラウザの時計を実時間に合わせ、
    // 有効期限内なら本人確認を省く振る舞いを確かめられるようにする
    await page.clock.setSystemTime(new Date())
    const email = newEmail('sso')
    await signInWithSSO(page, { email })
    await expect(page).toHaveURL('/')
    await openAccountSettings(page)

    await page.getByRole('button', { name: '連携を解除' }).click()
    const passwordRequired = page.getByRole('dialog', {
      name: '先にパスワードを設定してください',
    })
    await passwordRequired
      .getByRole('button', { name: 'パスワードを設定' })
      .click()
    await reauthWithIdp(page, email)
    await setupPassword(page, NEW_PASSWORD)

    // パスワードの設定前に済ませた本人確認が有効期限内のため、本人確認を求められない
    await page.getByRole('button', { name: '連携を解除' }).click()
    const unlink = page.getByRole('dialog', { name: 'IdP連携を解除しますか？' })
    await unlink.getByRole('button', { name: '解除する' }).click()
    await expect(unlink).toBeHidden()
    await expect(page.getByText('IdP連携を解除しました')).toBeVisible()
    await expect(
      page.getByText('連携しているIdPアカウントはありません。'),
    ).toBeVisible()

    expect(await loginFromScratch(page, email, NEW_PASSWORD)).toBe(200)
    await expect(page).toHaveURL('/')

    await test.step('同じIdPアカウントでSSOログインすると、未連携として連携画面へ進む', async () => {
      await page.context().clearCookies()
      await signInWithSSO(page, { email })
      await expect(page).toHaveURL('/sso/link')
    })
  })

  test('退会すると、ログイン画面に戻って同じ認証情報でログインできず、共有リンクも他のユーザーのカレンダーに追加した予定も消える', async ({
    page,
    anonymousPage,
    user,
    createUser,
    signIn,
  }) => {
    const sharedTitle = '退会するユーザーが共有した予定'
    const viewerTitle = '共有を受けたユーザー自身の予定'
    const event = await user.api.createEvent({
      title: sharedTitle,
      startAt: atFixedDay(nextDayAt(14)),
      endAt: atFixedDay(nextDayAt(15)),
    })
    const sharePath = await user.api.createShare(event.id)
    const viewer = await createUser()
    await viewer.api.subscribe(sharePath)
    await viewer.api.createEvent({
      title: viewerTitle,
      startAt: atFixedDay(nextDayAt(10)),
      endAt: atFixedDay(nextDayAt(11)),
    })

    await signIn(user)
    await openAccountSettings(page)
    await page.getByRole('button', { name: '退会する', exact: true }).click()
    await reauthWithPassword(page, user.password)
    await page
      .getByRole('dialog', { name: '退会しますか？' })
      .getByRole('button', { name: '退会する' })
      .click()

    await expect(page).toHaveURL('/login')
    await expect(page.getByText('退会しました')).toBeVisible()

    const res = await submitLogin(page, user.email, user.password)
    expect(res.status()).toBe(401)

    await anonymousPage.goto(sharePath)
    await expect(
      anonymousPage.getByText('共有リンクが見つかりません'),
    ).toBeVisible()
    await expect(anonymousPage.getByText(sharedTitle)).toHaveCount(0)

    await signIn(viewer)
    // 自分の予定の表示で、カレンダーに翌日の予定が読み込まれたことを確かめてから、共有された予定がないことを見る
    const calendar = page.getByRole('table')
    await expect(calendar.getByText(viewerTitle)).toBeVisible()
    await expect(calendar.getByText(sharedTitle)).toHaveCount(0)
  })
})
