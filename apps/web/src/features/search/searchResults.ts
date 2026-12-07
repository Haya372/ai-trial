import type { TFunction } from 'i18next'
import type { EventResponse } from '../../api/generated'
import { pad } from '../../lib/dateFormat'

const WEEKDAY_KEYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const

export function splitByToday(
  events: EventResponse[],
  todayStartAt: string,
): { upcoming: EventResponse[]; past: EventResponse[] } {
  const todayStart = new Date(todayStartAt).getTime()
  const upcoming: EventResponse[] = []
  const past: EventResponse[] = []
  for (const e of events) {
    if (new Date(e.startAt).getTime() >= todayStart) {
      upcoming.push(e)
    } else {
      past.push(e)
    }
  }
  return { upcoming, past }
}

function formatDate(t: TFunction<'calendar'>, date: Date): string {
  return t('search.dateFormat', {
    year: date.getFullYear(),
    month: date.getMonth() + 1,
    day: date.getDate(),
    weekday: t(`search.weekday.${WEEKDAY_KEYS[date.getDay()]}`),
  })
}

function formatTime(date: Date): string {
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function isSameLocalDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  )
}

export function formatSearchDateRange(
  t: TFunction<'calendar'>,
  startAt: string,
  endAt: string,
): string {
  const start = new Date(startAt)
  const end = new Date(endAt)
  if (isSameLocalDay(start, end)) {
    return t('search.rangeSameDay', {
      date: formatDate(t, start),
      startTime: formatTime(start),
      endTime: formatTime(end),
    })
  }
  return t('search.rangeDiffDay', {
    startDate: formatDate(t, start),
    startTime: formatTime(start),
    endDate: formatDate(t, end),
    endTime: formatTime(end),
  })
}
