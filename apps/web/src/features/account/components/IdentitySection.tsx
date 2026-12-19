import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { AccountIdentityResponse } from '../../../api/generated'
import { linkedDateParts, providerLabel } from '../utils'
import AccountSection from './AccountSection'

interface IdentitySectionProps {
  identities: AccountIdentityResponse[]
  onUnlink: (provider: string) => void
}

export default function IdentitySection({
  identities,
  onUnlink,
}: IdentitySectionProps) {
  const { t } = useTranslation('account')
  return (
    <AccountSection title={t('identity.title')}>
      {identities.length === 0 ? (
        <Text>{t('identity.none')}</Text>
      ) : (
        <ul className="flex flex-col gap-4">
          {identities.map((identity) => (
            <li
              key={identity.provider}
              className="flex flex-col items-start gap-1"
            >
              <Text>{providerLabel(identity.provider, t)}</Text>
              <Text variant="caption">
                {t('identity.linkedAt', linkedDateParts(identity.linkedAt))}
              </Text>
              <Button
                variant="outline"
                onClick={() => onUnlink(identity.provider)}
              >
                {t('identity.unlinkButton')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </AccountSection>
  )
}
