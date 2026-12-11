import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

export default function WithdrawalSection() {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('withdrawal.title')}>
      <Text>{t('withdrawal.description')}</Text>
      <Button variant="destructive">{t('withdrawal.button')}</Button>
    </AccountSection>
  )
}
