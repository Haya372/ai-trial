import { Alert, AlertDescription, Button, Loading, Text } from '@repo/ui'
import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import FreeBusyDayList from '../components/FreeBusyDayList'
import { useFreeBusyViewQuery } from '../hooks/useFreeBusyViewQuery'
import { buildFreeBusyView } from '../view'

interface FreeBusyViewPageProps {
  token: string
  onUnauthorized: () => void
}

export default function FreeBusyViewPage({
  token,
  onUnauthorized,
}: FreeBusyViewPageProps) {
  const { t } = useTranslation('freebusy')
  const { data, error, isPending, isFetching, refetch } =
    useFreeBusyViewQuery(token)
  const isUnauthorized = error?.kind === 'unauthorized'
  const view = useMemo(
    () => (data ? buildFreeBusyView(data, t) : null),
    [data, t],
  )

  useEffect(() => {
    if (isUnauthorized) {
      onUnauthorized()
    }
  }, [isUnauthorized, onUnauthorized])

  if (data && view) {
    return (
      <main className="mx-auto flex max-w-xl flex-col gap-6 p-4">
        <div className="flex flex-col gap-2">
          <Text variant="h1">
            {t('view.title', { name: data.publisherDisplayName })}
          </Text>
          <Text>
            {view.timeZoneUnsupported
              ? t('view.timeZoneUnsupported', { timeZone: data.timezone })
              : t('view.timeZone', { timeZone: data.timezone })}
          </Text>
        </div>
        {view.days.length > 0 ? (
          <FreeBusyDayList days={view.days} />
        ) : (
          <Text>{t('view.empty')}</Text>
        )}
      </main>
    )
  }

  if (isPending) {
    return (
      <main className="mx-auto flex max-w-xl flex-col gap-6 p-4">
        <Loading label={t('view.loading')} />
      </main>
    )
  }

  if (isUnauthorized) {
    return null
  }

  if (error?.kind === 'invalid') {
    return (
      <main className="mx-auto flex max-w-xl flex-col gap-2 p-4">
        <Text variant="h1">{t('view.invalidTitle')}</Text>
        <Text>{t('view.invalidDescription')}</Text>
      </main>
    )
  }

  return (
    <main className="mx-auto flex max-w-xl flex-col items-start gap-2 p-4">
      <Alert variant="destructive">
        <AlertDescription>{t('view.fetchError')}</AlertDescription>
      </Alert>
      <Button
        variant="outline"
        loading={isFetching}
        onClick={() => void refetch()}
      >
        {t('view.reload')}
      </Button>
    </main>
  )
}
