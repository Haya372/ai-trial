import type { TFunction } from 'i18next'
import type {
  EventResponse,
  RecurrenceEnd,
  RecurrenceEndType,
  RecurrencePattern,
  RecurrencePatternMonthlyNth,
  RecurrenceSpec,
  RecurringSeriesResponse,
  UpdateEventRequestScope,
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

export const REPEAT_OPTIONS = [
  'none',
  'daily',
  'weekly',
  'biweekly',
  'monthly_day',
  'monthly_nth_1',
  'monthly_nth_2',
  'monthly_nth_3',
  'monthly_nth_4',
  'monthly_nth_last',
] as const
export type RepeatOption = (typeof REPEAT_OPTIONS)[number]

export const RECURRENCE_END_TYPES = [
  'indefinite',
  'until_date',
  'count',
] as const satisfies readonly RecurrenceEndType[]

export interface RecurrenceFormValues {
  repeat: RepeatOption
  endType: RecurrenceEndType
  untilDate: string
  count: string
}

const NTH_PREFIX = 'monthly_nth_'
const SPAN_YEARS = 2
const NUMBERED_NTHS = ['1', '2', '3', '4'] as const

function daysInMonth(year: number, monthIndex: number): number {
  return new Date(year, monthIndex + 1, 0).getDate()
}

export function toDateString(parts: ZonedDateParts): string {
  return `${parts.year}-${pad(parts.month)}-${pad(parts.day)}`
}

export function deviceTimezone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone
}

// value is a datetime-local value (device local time). Returns null while it
// is empty or half-typed.
export function localValueToZonedParts(
  value: string,
  timeZone: string,
): ZonedDateParts | null {
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return null
  return toZonedDateParts(date.toISOString(), timeZone)
}

export function toZonedDateString(value: string, timeZone: string): string {
  const parts = localValueToZonedParts(value, timeZone)
  return parts ? toDateString(parts) : ''
}

// Same rule as the backend's MonthlyNthCandidates, so the offered options are
// exactly the ones the API accepts for this start date. The date must be in
// the series timezone, which is what the backend checks against.
export function monthlyNthCandidates(
  parts: ZonedDateParts,
): RecurrencePatternMonthlyNth[] {
  const { day } = parts
  const out: RecurrencePatternMonthlyNth[] = []
  const week = Math.floor((day - 1) / 7)
  if (week < NUMBERED_NTHS.length) out.push(NUMBERED_NTHS[week])
  if (day + 7 > daysInMonth(parts.year, parts.month - 1)) {
    out.push('last')
  }
  return out
}

export function nthRepeatOption(
  nth: RecurrencePatternMonthlyNth,
): RepeatOption {
  return `${NTH_PREFIX}${nth}`
}

export function getRepeatOptions(parts: ZonedDateParts): RepeatOption[] {
  return [
    'none',
    'daily',
    'weekly',
    'biweekly',
    'monthly_day',
    ...monthlyNthCandidates(parts).map(nthRepeatOption),
  ]
}

function nthOf(option: RepeatOption): RecurrencePatternMonthlyNth | null {
  return option.startsWith(NTH_PREFIX)
    ? (option.slice(NTH_PREFIX.length) as RecurrencePatternMonthlyNth)
    : null
}

// Labels each option the way the detail view summarizes a series, using the
// start date in the timezone the series is (or will be) computed in.
export function repeatOptionLabel(
  option: RepeatOption,
  parts: ZonedDateParts,
  t: TFunction<'event'>,
): string {
  if (option === 'none') return t('recurrenceForm.repeatNone')
  return formatRecurrencePattern(t, toPattern(option), parts)
}

export interface RepeatItem {
  value: RepeatOption
  label: string
}

// kept is the series' own pattern while the user has not changed it. Its
// label comes from the original start so the form shows the series as it is,
// even after this occurrence is moved to another day, and it stays selectable
// when the move drops it from the current start's candidates.
export function getRepeatItems(
  current: ZonedDateParts,
  kept: { option: RepeatOption; parts: ZonedDateParts } | null,
  t: TFunction<'event'>,
): RepeatItem[] {
  const items = getRepeatOptions(current).map((value) => ({
    value,
    label:
      value === kept?.option
        ? repeatOptionLabel(value, kept.parts, t)
        : repeatOptionLabel(value, current, t),
  }))
  if (kept && !items.some((item) => item.value === kept.option)) {
    items.push({
      value: kept.option,
      label: repeatOptionLabel(kept.option, kept.parts, t),
    })
  }
  return items
}

// Same rule as the backend's spanLimit: a start on Feb 29 is capped at the
// end of February two years later.
export function spanLimitDate(startDate: string): string {
  const [y, m, d] = startDate.split('-').map(Number)
  const year = y + SPAN_YEARS
  const day = Math.min(d, daysInMonth(year, m - 1))
  return `${year}-${pad(m)}-${pad(day)}`
}

function toPattern(option: Exclude<RepeatOption, 'none'>): RecurrencePattern {
  const nth = nthOf(option)
  if (nth) return { type: 'monthly_nth_weekday', monthlyNth: nth }
  return {
    type: option as Exclude<RecurrencePattern['type'], 'monthly_nth_weekday'>,
  }
}

function toEnd(values: RecurrenceFormValues): RecurrenceEnd {
  switch (values.endType) {
    case 'until_date':
      return { type: 'until_date', untilDate: values.untilDate }
    case 'count':
      return { type: 'count', count: Number(values.count) }
    default:
      return { type: 'indefinite' }
  }
}

export function toRecurrenceSpec(
  values: RecurrenceFormValues,
  timezone: string,
): RecurrenceSpec | null {
  if (values.repeat === 'none') return null
  return { pattern: toPattern(values.repeat), end: toEnd(values), timezone }
}

export function toRecurrenceFormValues(
  series: RecurringSeriesResponse,
): RecurrenceFormValues {
  const { pattern, end } = series
  return {
    repeat:
      pattern.type === 'monthly_nth_weekday'
        ? nthRepeatOption(pattern.monthlyNth ?? '1')
        : pattern.type,
    endType: end.type,
    untilDate: end.type === 'until_date' ? (end.untilDate ?? '') : '',
    count: end.type === 'count' && end.count != null ? String(end.count) : '',
  }
}

// Compares only the fields the request would carry, so a leftover value in a
// hidden input does not count as a change.
export function isRecurrenceChanged(
  values: RecurrenceFormValues,
  initial: RecurrenceFormValues,
): boolean {
  if (values.repeat !== initial.repeat) return true
  if (values.repeat === 'none') return false
  if (values.endType !== initial.endType) return true
  switch (values.endType) {
    case 'until_date':
      return values.untilDate !== initial.untilDate
    case 'count':
      return Number(values.count) !== Number(initial.count)
    default:
      return false
  }
}

export interface EditScopeAvailability {
  scopes: UpdateEventRequestScope[]
  dateChanged: boolean
}

export function getEditScopeAvailability(params: {
  values: RecurrenceFormValues & { startAt: string }
  initial: RecurrenceFormValues
  originalStartAt: string
  timezone: string
}): EditScopeAvailability {
  const { values, initial, originalStartAt, timezone } = params
  if (values.repeat === 'none')
    return { scopes: ['future'], dateChanged: false }
  if (isRecurrenceChanged(values, initial)) {
    return { scopes: ['future', 'all'], dateChanged: false }
  }
  // The backend keeps every occurrence on its date in the series timezone, so
  // the date is compared there, not in device local time.
  const newDate = toZonedDateString(values.startAt, timezone)
  const originalDate = toDateString(toZonedDateParts(originalStartAt, timezone))
  if (newDate !== originalDate) return { scopes: ['single'], dateChanged: true }
  return { scopes: ['single', 'future', 'all'], dateChanged: false }
}
