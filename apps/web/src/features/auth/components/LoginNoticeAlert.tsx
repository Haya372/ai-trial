import { Alert, AlertDescription } from '@repo/ui'
import { useTranslation } from 'react-i18next'

export type LoginNoticeKind = 'twoFactorExpired'

interface LoginNoticeAlertProps {
  kind: LoginNoticeKind
}

export function LoginNoticeAlert({ kind }: LoginNoticeAlertProps): JSX.Element {
  const { t } = useTranslation('auth')
  return (
    <Alert variant="destructive">
      <AlertDescription>{t(`login.notices.${kind}`)}</AlertDescription>
    </Alert>
  )
}
