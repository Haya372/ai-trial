import pg from 'pg'

// 送信ワーカー（EMAIL_SENDER_WORKER_ENABLED）は E2E では動かさないため、再設定メールは pending のまま
// template_params に再設定リンクが残る。送信の実装（#465）が入るまでは、受信の代わりにここから読む
const SELECT_RESET_URL = `
  SELECT template_params->>'resetUrl' AS reset_url
  FROM email_notifications
  WHERE recipient_email = $1 AND kind = 'password_reset' AND status = 'pending'
  ORDER BY requested_at DESC
  LIMIT 1
`

/** 宛先のメールアドレスに送信待ちの再設定メールがあれば、その再設定リンクの「パス + フラグメント」を返す */
export async function readPasswordResetPath(email: string): Promise<string> {
  const connectionString = process.env.DATABASE_URL
  if (!connectionString) {
    throw new Error(
      'DATABASE_URL is not set; it is required to read the password reset email',
    )
  }

  const client = new pg.Client({ connectionString })
  await client.connect()
  try {
    const { rows } = await client.query<{ reset_url: string | null }>(
      SELECT_RESET_URL,
      [email],
    )
    const resetUrl = rows[0]?.reset_url
    if (!resetUrl) {
      throw new Error(`no pending password reset email for ${email}`)
    }
    // WEB_APP_ORIGIN と baseURL が異なるサーバーを再利用した場合でも、テストの baseURL で開くため
    const url = new URL(resetUrl)
    return url.pathname + url.hash
  } finally {
    await client.end()
  }
}
