import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

interface EmailSectionProps {
  email: string
  onChange: () => void
}

export default function EmailSection({ email, onChange }: EmailSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('email.title')}>
      <Text>{email}</Text>
      <Button variant="outline" onClick={onChange}>
        {t('email.changeButton')}
      </Button>
    </AccountSection>
  )
}
