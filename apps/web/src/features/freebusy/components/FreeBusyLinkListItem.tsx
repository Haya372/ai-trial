import { Button, Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { FreeBusyLinkSummary } from '../../../api/generated'
import { formatFreeBusyLink } from '../format'

interface FreeBusyLinkListItemProps {
  link: FreeBusyLinkSummary
  deviceTimeZone: string | undefined
  onRevoke: (link: FreeBusyLinkSummary) => void
}

export default function FreeBusyLinkListItem({
  link,
  deviceTimeZone,
  onRevoke,
}: FreeBusyLinkListItemProps) {
  const { t } = useTranslation('freebusy')
  const f = formatFreeBusyLink(link, deviceTimeZone, t)
  return (
    <li className="flex items-start justify-between gap-4 py-3">
      <div className="flex min-w-0 flex-col gap-1 text-sm">
        <span className="font-semibold">{f.recipientNote}</span>
        <span>{f.period}</span>
        <span>
          {f.weekdays} {f.timeWindow}
          {f.timeZoneLabel}
        </span>
        <span>{f.expiresAt}</span>
        <span>{f.createdAt}</span>
        {f.timeZoneUnsupported && (
          <Text variant="caption">
            {t('list.timeZoneUnsupported', { timeZone: link.timezone })}
          </Text>
        )}
      </div>
      <Button
        variant="outline"
        aria-label={
          link.recipientNote
            ? t('list.revokeAriaLabelWithNote', {
                note: link.recipientNote,
                period: f.period,
              })
            : t('list.revokeAriaLabel', { name: f.period })
        }
        onClick={() => onRevoke(link)}
      >
        {t('list.revoke')}
      </Button>
    </li>
  )
}
