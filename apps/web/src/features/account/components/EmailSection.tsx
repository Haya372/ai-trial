import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

interface EmailSectionProps {
  email: string
}

export default function EmailSection({ email }: EmailSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('email.title')}>
      <Text>{email}</Text>
      <Button variant="outline">{t('email.changeButton')}</Button>
    </AccountSection>
  )
}
