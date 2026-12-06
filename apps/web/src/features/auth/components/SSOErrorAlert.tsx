import { Alert, AlertDescription } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { SSOErrorKind } from '../sso'

export function SSOErrorAlert({ kind }: { kind: SSOErrorKind }) {
  const { t } = useTranslation('auth')
  return (
    <Alert variant="destructive">
      <AlertDescription>{t(`sso.errors.${kind}`)}</AlertDescription>
    </Alert>
  )
}
