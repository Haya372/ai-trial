import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { AccountTwoFactorResponse } from '../../../api/generated'
import { localDateParts } from '../utils'
import AccountSection from './AccountSection'

interface TwoFactorSectionProps {
  hasPassword: boolean
  twoFactor: AccountTwoFactorResponse
  onEnable: () => void
}

export default function TwoFactorSection({
  hasPassword,
  twoFactor,
  onEnable,
}: TwoFactorSectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('twoFactor.title')}>
      {/* Checked before hasPassword: an enabled account always has a
          password, so a stale hasPassword must not hide the enabled state. */}
      {twoFactor.enabled ? (
        <>
          <Text>
            {t(
              'twoFactor.enabledStatus',
              localDateParts(twoFactor.enabledAt ?? ''),
            )}
          </Text>
          <Text>
            {t('twoFactor.recoveryCodeRemaining', {
              count: twoFactor.recoveryCodeRemaining ?? 0,
            })}
          </Text>
        </>
      ) : hasPassword ? (
        <>
          <Text>{t('twoFactor.description')}</Text>
          <Button variant="outline" onClick={onEnable}>
            {t('twoFactor.enableButton')}
          </Button>
        </>
      ) : (
        <Text>{t('twoFactor.passwordRequired')}</Text>
      )}
    </AccountSection>
  )
}
