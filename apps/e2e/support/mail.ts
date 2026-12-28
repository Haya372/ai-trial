import pg from 'pg'

type EmailKind =
  | 'password_reset'
  | 'email_change_confirmation'
  | 'email_change_notification'
  | 'two_factor_enabled'

// 送信ワーカー（EMAIL_SENDER_WORKER_ENABLED）は E2E では動かさないため、メールは pending のまま
// template_params にリンクなどの差し込み値が残る。送信の実装（#465）が入るまでは、受信の代わりにここから読む
const SELECT_PENDING_PARAMS = `
  SELECT template_params
  FROM email_notifications
  WHERE recipient_email = $1 AND kind = $2 AND status = 'pending'
  ORDER BY requested_at DESC
  LIMIT 1
`

/** 宛先のメールアドレスへの送信待ちのメールのうち、指定した種類の最新のものの差し込み値を返す */
async function readPendingEmailParams(
  email: string,
  kind: EmailKind,
): Promise<Record<string, string>> {
  const connectionString = process.env.DATABASE_URL
  if (!connectionString) {
    throw new Error(
      'DATABASE_URL is not set; it is required to read the pending emails',
    )
  }

  const client = new pg.Client({ connectionString })
  await client.connect()
  try {
    const { rows } = await client.query<{
      template_params: Record<string, string>
    }>(SELECT_PENDING_PARAMS, [email, kind])
    const row = rows[0]
    if (!row) {
      throw new Error(`no pending ${kind} email for ${email}`)
    }
    return row.template_params
  } finally {
    await client.end()
  }
}

async function readPendingEmailParam(
  email: string,
  kind: EmailKind,
  key: string,
): Promise<string> {
  const value = (await readPendingEmailParams(email, kind))[key]
  if (!value) {
    throw new Error(`pending ${kind} email for ${email} has no ${key}`)
  }
  return value
}

/** 宛先のメールアドレスに送信待ちの再設定メールがあれば、その再設定リンクを返す */
export function readPasswordResetUrl(email: string): Promise<string> {
  return readPendingEmailParam(email, 'password_reset', 'resetUrl')
}

/** 変更先のメールアドレスに送信待ちの確認メールがあれば、その確認リンクを返す */
export function readEmailChangeConfirmationUrl(email: string): Promise<string> {
  return readPendingEmailParam(
    email,
    'email_change_confirmation',
    'confirmationUrl',
  )
}

/** 変更前のメールアドレスに送信待ちの変更通知メールがあれば、その変更日時を返す */
export function readEmailChangeNotifiedAt(email: string): Promise<string> {
  return readPendingEmailParam(email, 'email_change_notification', 'changedAt')
}

/** 登録メールアドレスに送信待ちの有効化の通知メールがあれば、その有効化日時（日本時間の表示用文字列）を返す */
export function readTwoFactorEnabledAt(email: string): Promise<string> {
  return readPendingEmailParam(email, 'two_factor_enabled', 'activatedAt')
}
