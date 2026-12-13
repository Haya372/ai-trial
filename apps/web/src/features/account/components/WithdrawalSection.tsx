import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import AccountSection from './AccountSection'

interface WithdrawalSectionProps {
  onWithdraw: () => void
}

export default function WithdrawalSection({
  onWithdraw,
}: WithdrawalSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('withdrawal.title')}>
      <Text>{t('withdrawal.description')}</Text>
      <Button variant="destructive" onClick={onWithdraw}>
        {t('withdrawal.button')}
      </Button>
    </AccountSection>
  )
}
