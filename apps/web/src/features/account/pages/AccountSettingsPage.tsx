import { Alert, AlertDescription, Button, Loading, Text } from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import EmailSection from '../components/EmailSection'
import IdentitySection from '../components/IdentitySection'
import PasswordSection from '../components/PasswordSection'
import WithdrawalSection from '../components/WithdrawalSection'
import {
  AccountUnauthorizedError,
  useAccountQuery,
} from '../hooks/useAccountQuery'

interface AccountSettingsPageProps {
  onUnauthorized: () => void
}

export default function AccountSettingsPage({
  onUnauthorized,
}: AccountSettingsPageProps) {
  const { t } = useTranslation('account')
  const { data, error, isPending, isFetching, refetch } = useAccountQuery()
  const isUnauthorized = error instanceof AccountUnauthorizedError

  useEffect(() => {
    if (isUnauthorized) {
      onUnauthorized()
    }
  }, [isUnauthorized, onUnauthorized])

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6 p-4">
      <Link
        to="/"
        className="text-sm text-primary underline-offset-4 hover:underline"
      >
        {t('page.backToCalendar')}
      </Link>
      <Text variant="h1">{t('page.title')}</Text>
      {data ? (
        <>
          <EmailSection email={data.email} />
          <PasswordSection hasPassword={data.hasPassword} />
          <IdentitySection identities={data.identities} />
          <WithdrawalSection />
        </>
      ) : isPending ? (
        <Loading label={t('page.loading')} />
      ) : isUnauthorized ? null : (
        <div className="flex flex-col items-start gap-2">
          <Alert variant="destructive">
            <AlertDescription>{t('page.fetchError')}</AlertDescription>
          </Alert>
          <Button
            variant="outline"
            loading={isFetching}
            onClick={() => void refetch()}
          >
            {t('page.reload')}
          </Button>
        </div>
      )}
    </div>
  )
}
