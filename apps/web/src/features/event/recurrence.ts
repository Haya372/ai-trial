import type { TFunction } from 'i18next'
import type {
  RecurrenceEnd,
  RecurrenceEndType,
  RecurrencePattern,
  RecurrencePatternMonthlyNth,
  RecurrenceSpec,
} from '../../api/generated'
import { pad } from '../../lib/dateFormat'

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

// Fields that can carry a 400 error from POST /events (useEventForm). The
// server judges them against the start and the pattern, so they are checked
// again when those change instead of keeping a stale server message.
export const SERVER_CHECKED_FIELDS: (keyof RecurrenceFormValues)[] = [
  'untilDate',
  'count',
]

const NTH_PREFIX = 'monthly_nth_'
const SPAN_YEARS = 2
const NUMBERED_NTHS = ['1', '2', '3', '4'] as const

function daysInMonth(year: number, monthIndex: number): number {
  return new Date(year, monthIndex + 1, 0).getDate()
}

// Same rule as the backend's MonthlyNthCandidates, so the offered options are
// exactly the ones POST /events accepts for this start date.
export function monthlyNthCandidates(
  date: Date,
): RecurrencePatternMonthlyNth[] {
  const day = date.getDate()
  const out: RecurrencePatternMonthlyNth[] = []
  const week = Math.floor((day - 1) / 7)
  if (week < NUMBERED_NTHS.length) out.push(NUMBERED_NTHS[week])
  if (day + 7 > daysInMonth(date.getFullYear(), date.getMonth())) {
    out.push('last')
  }
  return out
}

export function nthRepeatOption(
  nth: RecurrencePatternMonthlyNth,
): RepeatOption {
  return `${NTH_PREFIX}${nth}`
}

export function getRepeatOptions(startAt: Date): RepeatOption[] {
  return [
    'none',
    'daily',
    'weekly',
    'biweekly',
    'monthly_day',
    ...monthlyNthCandidates(startAt).map(nthRepeatOption),
  ]
}

function nthOf(option: RepeatOption): RecurrencePatternMonthlyNth | null {
  return option.startsWith(NTH_PREFIX)
    ? (option.slice(NTH_PREFIX.length) as RecurrencePatternMonthlyNth)
    : null
}

export function repeatOptionLabel(
  option: RepeatOption,
  startAt: Date,
  t: TFunction<'event'>,
): string {
  const day = startAt.getDay() as 0 | 1 | 2 | 3 | 4 | 5 | 6
  const weekday = t(`recurrence.weekdays.${day}`)
  const nth = nthOf(option)
  if (nth) {
    return t('recurrence.options.monthlyNth', {
      nth: t(`recurrence.nth.${nth}`),
      weekday,
    })
  }
  switch (option) {
    case 'none':
      return t('recurrence.options.none')
    case 'daily':
      return t('recurrence.options.daily')
    case 'weekly':
      return t('recurrence.options.weekly', { weekday })
    case 'biweekly':
      return t('recurrence.options.biweekly', { weekday })
    default:
      return t('recurrence.options.monthlyDay', { day: startAt.getDate() })
  }
}

// Same rule as the backend's spanLimit: a start on Feb 29 is capped at the
// end of February two years later.
export function spanLimitDate(startDate: string): string {
  const [y, m, d] = startDate.split('-').map(Number)
  const year = y + SPAN_YEARS
  const day = Math.min(d, daysInMonth(year, m - 1))
  return `${year}-${pad(m)}-${pad(day)}`
}

function toPattern(option: RepeatOption): RecurrencePattern {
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
