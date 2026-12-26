import { Text } from '@repo/ui'
import { useTranslation } from 'react-i18next'
import type { FreeBusyViewDay } from '../view'

interface FreeBusyDayListProps {
  days: FreeBusyViewDay[]
}

export default function FreeBusyDayList({ days }: FreeBusyDayListProps) {
  const { t } = useTranslation('freebusy')
  return (
    <div className="flex flex-col gap-6">
      {days.map((day) => (
        <section key={day.key} aria-label={day.heading}>
          <Text variant="h2">{day.heading}</Text>
          <ul className="mt-2 flex flex-col gap-1">
            {day.slots.map((slot) => (
              <li
                key={slot.key}
                className={`flex gap-4 rounded px-2 py-1 text-sm ${
                  slot.status === 'busy' ? 'bg-muted' : ''
                }`}
              >
                <span className="w-28 tabular-nums">{slot.timeRange}</span>
                <span>{t(`view.status.${slot.status}`)}</span>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
