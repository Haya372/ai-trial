import type { TFunction } from 'i18next'
import type {
  EventResponse,
  RecurrenceEnd,
  RecurrencePattern,
  RecurringSeriesResponse,
} from '../../api/generated'
import { pad } from '../../lib/dateFormat'

export interface ZonedDateParts {
  year: number
  month: number // 1-12
  day: number // 1-31
  weekday: number // 0 (Sun) - 6 (Sat)
}

const WEEKDAY_KEYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const

export function isRecurringEvent<
  T extends Pick<EventResponse, 'recurringSeries' | 'isSubscribed'>,
>(event: T): event is T & { recurringSeries: RecurringSeriesResponse } {
  // The API already returns null for subscribed events, but SPEC-009 makes
  // hiding the recurrence for them a UI requirement too.
  return event.recurringSeries != null && !event.isSubscribed
}

function zonedFormatter(timeZone: string): Intl.DateTimeFormat {
  const options: Intl.DateTimeFormatOptions = {
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    weekday: 'short',
  }
  try {
    return new Intl.DateTimeFormat('en-US', { ...options, timeZone })
  } catch {
    // The backend validated the name with its own tz database; a browser with
    // older tz data may not know it. A nearby answer beats no summary.
    return new Intl.DateTimeFormat('en-US', options)
  }
}

export function toZonedDateParts(
  iso: string,
  timeZone: string,
): ZonedDateParts {
  const parts = zonedFormatter(timeZone).formatToParts(new Date(iso))
  const get = (type: Intl.DateTimeFormatPartTypes) =>
    parts.find((p) => p.type === type)?.value ?? ''
  const weekdayShort = get('weekday').toLowerCase()
  return {
    year: Number(get('year')),
    month: Number(get('month')),
    day: Number(get('day')),
    weekday: WEEKDAY_KEYS.indexOf(
      weekdayShort as (typeof WEEKDAY_KEYS)[number],
    ),
  }
}

export function formatRecurrencePattern(
  t: TFunction<'event'>,
  pattern: RecurrencePattern,
  parts: ZonedDateParts,
): string {
  const weekday = t(`recurrence.weekday.${WEEKDAY_KEYS[parts.weekday]}`)
  switch (pattern.type) {
    case 'daily':
      return t('recurrence.pattern.daily')
    case 'weekly':
      return t('recurrence.pattern.weekly', { weekday })
    case 'biweekly':
      return t('recurrence.pattern.biweekly', { weekday })
    case 'monthly_day':
      return t('recurrence.pattern.monthlyDay', { day: parts.day })
    case 'monthly_nth_weekday':
      // N comes from the user's explicit choice: the 4th and the last weekday
      // can fall on the same date, so it cannot be derived from startAt.
      if (pattern.monthlyNth === 'last') {
        return t('recurrence.pattern.monthlyLastWeekday', { weekday })
      }
      return t('recurrence.pattern.monthlyNthWeekday', {
        nth: t(`recurrence.nth.${pattern.monthlyNth ?? '1'}`),
        weekday,
      })
  }
}

export function formatRecurrenceEnd(
  t: TFunction<'event'>,
  end: RecurrenceEnd,
): string {
  switch (end.type) {
    case 'indefinite':
      return t('recurrence.end.indefinite')
    case 'until_date': {
      if (!end.untilDate) return ''
      // Already a local date in the series timezone; parsing it with Date
      // would treat it as UTC midnight and could shift the day.
      const [year, month, day] = end.untilDate.split('-')
      return t('recurrence.end.untilDate', {
        year,
        month: pad(Number(month)),
        day: pad(Number(day)),
        monthNumber: Number(month),
        dayNumber: Number(day),
      })
    }
    case 'count':
      if (end.count == null) return ''
      return t('recurrence.end.count', { count: end.count })
  }
}

export function formatRecurrenceSummary(
  t: TFunction<'event'>,
  series: RecurringSeriesResponse,
  startAt: string,
): string {
  const pattern = formatRecurrencePattern(
    t,
    series.pattern,
    toZonedDateParts(startAt, series.timezone),
  )
  const end = formatRecurrenceEnd(t, series.end)
  if (!end) return pattern
  return t('recurrence.summary', { pattern, end })
}
