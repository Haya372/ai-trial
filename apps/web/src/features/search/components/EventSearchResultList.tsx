import { RecurringIcon } from '@repo/ui'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import type { EventResponse } from '../../../api/generated'
import { isRecurringEvent } from '../../event/recurrence'
import { formatSearchDateRange } from '../searchResults'

interface EventSearchResultListProps {
  upcoming: EventResponse[]
  past: EventResponse[]
  hasMore: boolean
  onEventClick: (event: EventResponse) => void
}

interface ResultSectionProps {
  heading: string
  events: EventResponse[]
  onEventClick: (event: EventResponse) => void
}

function ResultSection({ heading, events, onEventClick }: ResultSectionProps) {
  const { t } = useTranslation('calendar')
  const headingId = useId()
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-1">
      <h3 id={headingId} className="text-xs text-muted-foreground">
        {heading}
      </h3>
      <ul className="flex flex-col">
        {events.map((event) => (
          <li key={event.id}>
            <button
              type="button"
              onClick={() => onEventClick(event)}
              className="flex w-full flex-col items-start rounded-md px-2 py-1.5 text-left hover:bg-muted"
            >
              <span
                title={event.title}
                className="flex w-full min-w-0 items-center gap-1 text-sm"
              >
                {isRecurringEvent(event) && (
                  <RecurringIcon label={t('page.recurringIconLabel')} />
                )}
                <span className="truncate">{event.title}</span>
              </span>
              <span className="text-xs text-muted-foreground">
                {formatSearchDateRange(t, event.startAt, event.endAt)}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

export default function EventSearchResultList({
  upcoming,
  past,
  hasMore,
  onEventClick,
}: EventSearchResultListProps) {
  const { t } = useTranslation('calendar')
  return (
    <div className="flex flex-col gap-3">
      {upcoming.length > 0 && (
        <ResultSection
          heading={t('search.upcoming')}
          events={upcoming}
          onEventClick={onEventClick}
        />
      )}
      {past.length > 0 && (
        <ResultSection
          heading={t('search.past')}
          events={past}
          onEventClick={onEventClick}
        />
      )}
      {hasMore && (
        <p className="text-xs text-muted-foreground">
          {t('search.hasMoreNotice')}
        </p>
      )}
    </div>
  )
}
