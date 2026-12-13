import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

interface PasswordSectionProps {
  hasPassword: boolean
  onSetup: () => void
}

export default function PasswordSection({
  hasPassword,
  onSetup,
}: PasswordSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('password.title')}>
      {hasPassword ? (
        <Button variant="outline">{t('password.changeButton')}</Button>
      ) : (
        <>
          <Text>{t('password.notSet')}</Text>
          <Button variant="outline" onClick={onSetup}>
            {t('password.setupButton')}
          </Button>
        </>
      )}
    </AccountSection>
  )
}
