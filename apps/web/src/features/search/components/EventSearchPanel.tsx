import { Button, Loading } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { EventResponse } from '../../../api/generated'
import { useEventSearchQuery } from '../hooks/useEventSearchQuery'
import { splitByToday } from '../searchResults'
import EventSearchResultList from './EventSearchResultList'

interface EventSearchPanelProps {
  q: string
  todayStartAt: string
  onClose: () => void
  onEventClick: (event: EventResponse) => void
}

export default function EventSearchPanel({
  q,
  todayStartAt,
  onClose,
  onEventClick,
}: EventSearchPanelProps) {
  const { t } = useTranslation('calendar')
  const { data, isPending } = useEventSearchQuery(q, todayStartAt)

  function title(): string {
    if (!data) return t('search.titleWithoutCount', { q })
    if (data.hasMore) return t('search.titleHasMore', { q })
    return t('search.title', { q, count: data.events.length })
  }

  function body() {
    if (isPending) return <Loading label={t('search.loading')} />
    // A failed refetch keeps the previous data, and those results stay
    // visible rather than being replaced by the error.
    if (!data) {
      return <p className="text-sm text-destructive">{t('search.error')}</p>
    }
    if (data.events.length === 0) {
      return (
        <p className="text-sm text-muted-foreground">
          {t('search.empty', { q })}
        </p>
      )
    }
    // 日付が変わっても検索を実行した時点の今日で分ける（SPEC-013）
    const { upcoming, past } = splitByToday(data.events, todayStartAt)
    return (
      <EventSearchResultList
        upcoming={upcoming}
        past={past}
        hasMore={data.hasMore}
        onEventClick={onEventClick}
      />
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-start justify-between gap-2">
        <h2 className="min-w-0 text-sm font-semibold break-all">{title()}</h2>
        <Button variant="ghost" size="sm" onClick={onClose}>
          {t('search.close')}
        </Button>
      </div>
      {body()}
    </div>
  )
}
