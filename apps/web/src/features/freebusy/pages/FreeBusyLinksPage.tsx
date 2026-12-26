import { Alert, AlertDescription, Button, Loading, Text } from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  FreeBusyLinkSummary,
  FreeBusyLinkWithToken,
} from '../../../api/generated'
import { freeBusyLinksKeys } from '../../../lib/queryKeys'
import IssueFreeBusyLinkDialog from '../components/IssueFreeBusyLinkDialog'
import FreeBusyLinkList from '../components/FreeBusyLinkList'
import RevokeFreeBusyLinkDialog from '../components/RevokeFreeBusyLinkDialog'
import { useFreeBusyLinkRevoke } from '../hooks/useFreeBusyLinkRevoke'
import {
  FreeBusyLinksUnauthorizedError,
  useFreeBusyLinksQuery,
} from '../hooks/useFreeBusyLinksQuery'

interface FreeBusyLinksPageProps {
  onUnauthorized: () => void
}

export default function FreeBusyLinksPage({
  onUnauthorized,
}: FreeBusyLinksPageProps) {
  const { t } = useTranslation('freebusy')
  const queryClient = useQueryClient()
  const { data, error, isPending, isFetching, refetch } =
    useFreeBusyLinksQuery()
  const isUnauthorized = error instanceof FreeBusyLinksUnauthorizedError
  const revoke = useFreeBusyLinkRevoke({ onUnauthorized })
  const [issueOpen, setIssueOpen] = useState(false)

  useEffect(() => {
    if (isUnauthorized) {
      onUnauthorized()
    }
  }, [isUnauthorized, onUnauthorized])

  async function handleIssuedClose(link: FreeBusyLinkWithToken) {
    const summary: FreeBusyLinkSummary = {
      id: link.id,
      recipientNote: link.recipientNote,
      startDate: link.startDate,
      endDate: link.endDate,
      weekdays: link.weekdays,
      startMinute: link.startMinute,
      endMinute: link.endMinute,
      timezone: link.timezone,
      expiresAt: link.expiresAt,
      createdAt: link.createdAt,
    }
    // A fetch that started before the close would drop the new row.
    await queryClient.cancelQueries({ queryKey: freeBusyLinksKeys.list })
    // Without a list (still loading or failed), the fetch or a reload shows the
    // link; creating a one-row list would hide the failure and the reload button.
    queryClient.setQueryData<FreeBusyLinkSummary[]>(
      freeBusyLinksKeys.list,
      (old) => (old ? [summary, ...old] : old),
    )
    setIssueOpen(false)
  }

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-6 p-4">
      <Link
        to="/"
        className="text-sm text-primary underline-offset-4 hover:underline"
      >
        {t('page.backToCalendar')}
      </Link>
      <Text variant="h1">{t('page.title')}</Text>
      <div>
        <Button variant="primary" onClick={() => setIssueOpen(true)}>
          {t('page.issueButton')}
        </Button>
      </div>
      {data ? (
        data.length > 0 ? (
          <FreeBusyLinkList links={data} onRevoke={revoke.requestRevoke} />
        ) : (
          <Text>{t('list.empty')}</Text>
        )
      ) : isPending ? (
        <Loading label={t('list.loading')} />
      ) : isUnauthorized ? null : (
        <div className="flex flex-col items-start gap-2">
          <Alert variant="destructive">
            <AlertDescription>{t('list.fetchError')}</AlertDescription>
          </Alert>
          <Button
            variant="outline"
            loading={isFetching}
            onClick={() => void refetch()}
          >
            {t('list.reload')}
          </Button>
        </div>
      )}
      <RevokeFreeBusyLinkDialog
        open={revoke.target !== null}
        isRevoking={revoke.isRevoking}
        hasError={revoke.hasError}
        onConfirm={() => void revoke.confirmRevoke()}
        onCancel={revoke.cancelRevoke}
      />
      <IssueFreeBusyLinkDialog
        open={issueOpen}
        onCancel={() => setIssueOpen(false)}
        onIssuedClose={handleIssuedClose}
        onUnauthorized={onUnauthorized}
      />
    </div>
  )
}
