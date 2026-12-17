import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

interface PasswordSectionProps {
  hasPassword: boolean
  onChange: () => void
  onSetup: () => void
}

export default function PasswordSection({
  hasPassword,
  onChange,
  onSetup,
}: PasswordSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('password.title')}>
      {hasPassword ? (
        <Button variant="outline" onClick={onChange}>
          {t('password.changeButton')}
        </Button>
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
