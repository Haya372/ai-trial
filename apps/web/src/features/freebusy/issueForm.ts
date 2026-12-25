import type {
  CreateFreeBusyLinkRequest,
  ValidationErrorDetail,
} from '../../api/generated'
import { pad } from '../../lib/dateFormat'

export type IssueFormValues = {
  recipientNote: string
  startDate: string // 'YYYY-MM-DD', '' if empty
  endDate: string // same
  weekdays: number[] // 1 (Mon) to 7 (Sun)
  startMinute: number // 0-1440, multiple of 30
  endMinute: number // same
  expiresAt: string // datetime-local 'YYYY-MM-DDTHH:mm', '' if empty
}

/** Where to show an error. 'form' means the dialog-level common message. */
export type IssueErrorField =
  | 'recipientNote'
  | 'startDate'
  | 'endDate'
  | 'period'
  | 'weekdays'
  | 'timeWindow'
  | 'expiresAt'

export type IssueErrorKey =
  | 'noteTooLong'
  | 'periodRequired'
  | 'startDatePast'
  | 'endBeforeStart'
  | 'periodTooLong'
  | 'noWeekday'
  | 'noMatchingDay'
  | 'invalidTimeWindow'
  | 'noFutureWindow'
  | 'expiresAtRequired'
  | 'expiresAtNotInFuture'
  | 'expiresAtAfterPeriod'

export type IssueFieldErrors = Partial<Record<IssueErrorField, IssueErrorKey>>

function formatLocalDate(d: Date): string {
  const y = d.getFullYear()
  const m = d.getMonth() + 1
  const day = d.getDate()
  return `${y}-${pad(m)}-${pad(day)}`
}

function addLocalDays(date: Date, n: number): Date {
  // Use local year/month/day to avoid DST-day 23/25-hour shifts (design §初期値).
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + n)
}

/** Initial form values: next-week Mon–Sun, Mon–Fri, 9:00–18:00, expires end+1 day. */
export function defaultIssueFormValues(now: Date): IssueFormValues {
  // getDay(): 0=Sun, 1=Mon, …, 6=Sat → ISO weekday: 1=Mon…7=Sun
  const isoDay = now.getDay() === 0 ? 7 : now.getDay()
  const startDate = addLocalDays(now, 7 - (isoDay - 1))
  const endDate = addLocalDays(startDate, 6)
  const startDateStr = formatLocalDate(startDate)
  const endDateStr = formatLocalDate(endDate)
  return {
    recipientNote: '',
    startDate: startDateStr,
    endDate: endDateStr,
    weekdays: [1, 2, 3, 4, 5],
    startMinute: 540,
    endMinute: 1080,
    expiresAt: expiresAtForEndDate(endDateStr) ?? '',
  }
}

/** datetime-local value for the day after endDate at 00:00. null when endDate is empty or invalid. */
export function expiresAtForEndDate(endDate: string): string | null {
  if (!endDate) return null
  const parts = endDate.split('-').map(Number)
  if (parts.length !== 3 || parts.some(isNaN)) return null
  const [y, m, d] = parts
  const next = new Date(y, m - 1, d + 1)
  // Sanity-check: the resulting date must be valid.
  if (isNaN(next.getTime())) return null
  const ny = next.getFullYear()
  const nm = next.getMonth() + 1
  const nd = next.getDate()
  return `${ny}-${pad(nm)}-${pad(nd)}T00:00`
}

/** Count days between two 'YYYY-MM-DD' strings inclusive, using UTC to avoid DST. */
function daysBetweenInclusive(start: string, end: string): number {
  const [sy, sm, sd] = start.split('-').map(Number)
  const [ey, em, ed] = end.split('-').map(Number)
  return (Date.UTC(ey, em - 1, ed) - Date.UTC(sy, sm - 1, sd)) / 86_400_000 + 1
}

/** Build today's local 'YYYY-MM-DD' from a Date without using toISOString (which is UTC). */
function localDateString(d: Date): string {
  return formatLocalDate(d)
}

/** Check whether the period contains at least one day matching weekdays. */
function hasMatchingDay(
  startDate: string,
  endDate: string,
  weekdays: number[],
): boolean {
  const [sy, sm, sd] = startDate.split('-').map(Number)
  const [ey, em, ed] = endDate.split('-').map(Number)
  const startUtc = Date.UTC(sy, sm - 1, sd)
  const endUtc = Date.UTC(ey, em - 1, ed)
  // Walk the period day by day (at most 60 days per constraint).
  for (let ms = startUtc; ms <= endUtc; ms += 86_400_000) {
    const d = new Date(ms)
    // ISO weekday from UTC date.
    const isoDay = d.getUTCDay() === 0 ? 7 : d.getUTCDay()
    if (weekdays.includes(isoDay)) return true
  }
  return false
}

/**
 * Determine whether any future window exists in the period for the given
 * time window and expiry.  Returns true when unsure (DST transition day).
 * Design §hasFutureWindow.
 */
function hasFutureWindow(
  values: IssueFormValues,
  now: Date,
  expiresAt: Date,
): boolean {
  const { startDate, endDate, weekdays, startMinute, endMinute } = values
  // Ceil now to the next whole minute.
  const nowCeil =
    now.getSeconds() !== 0 || now.getMilliseconds() !== 0
      ? new Date(
          now.getFullYear(),
          now.getMonth(),
          now.getDate(),
          now.getHours(),
          now.getMinutes() + 1,
        )
      : now

  const [sy, sm, sd] = startDate.split('-').map(Number)
  const [ey, em, ed] = endDate.split('-').map(Number)
  const startUtc = Date.UTC(sy, sm - 1, sd)
  const endUtc = Date.UTC(ey, em - 1, ed)

  for (let ms = startUtc; ms <= endUtc; ms += 86_400_000) {
    const d = new Date(ms)
    const year = d.getUTCFullYear()
    const month = d.getUTCMonth()
    const day = d.getUTCDate()
    // ISO weekday from UTC date.
    const isoDay = d.getUTCDay() === 0 ? 7 : d.getUTCDay()
    if (!weekdays.includes(isoDay)) continue

    // Check for DST transition: compare offset of day 0:00 and next day 0:00.
    const dayStart = new Date(year, month, day, 0, 0)
    const nextDayStart = new Date(year, month, day + 1, 0, 0)
    if (dayStart.getTimezoneOffset() !== nextDayStart.getTimezoneOffset()) {
      // D1: include this day without rejection.
      return true
    }

    const start = new Date(year, month, day, 0, startMinute)
    // endMinute=1440 becomes the next day's 0:00 (new Date handles overflow).
    const end = new Date(year, month, day, 0, endMinute)

    if (end > nowCeil && start < expiresAt) return true
  }
  return false
}

/** Validate form values. Returns only fields that have errors. */
export function validateIssueForm(
  values: IssueFormValues,
  now: Date,
): IssueFieldErrors {
  const errors: IssueFieldErrors = {}

  // recipientNote
  if ([...values.recipientNote.trim()].length > 50) {
    errors.recipientNote = 'noteTooLong'
  }

  // startDate
  if (!values.startDate) {
    errors.startDate = 'periodRequired'
  } else {
    const today = localDateString(now)
    if (values.startDate < today) {
      errors.startDate = 'startDatePast'
    }
  }

  // endDate
  if (!values.endDate) {
    errors.endDate = 'periodRequired'
  } else if (values.startDate && values.endDate < values.startDate) {
    errors.endDate = 'endBeforeStart'
  }

  // period (days count)
  if (
    values.startDate &&
    values.endDate &&
    !errors.endDate &&
    daysBetweenInclusive(values.startDate, values.endDate) > 60
  ) {
    errors.period = 'periodTooLong'
  }

  // weekdays
  if (values.weekdays.length === 0) {
    errors.weekdays = 'noWeekday'
  } else if (
    values.startDate &&
    values.endDate &&
    !errors.endDate &&
    !errors.period &&
    !hasMatchingDay(values.startDate, values.endDate, values.weekdays)
  ) {
    errors.weekdays = 'noMatchingDay'
  }

  // timeWindow
  if (values.startMinute >= values.endMinute) {
    errors.timeWindow = 'invalidTimeWindow'
  }

  // expiresAt
  if (!values.expiresAt) {
    errors.expiresAt = 'expiresAtRequired'
  } else {
    const expiresAtDate = new Date(values.expiresAt)
    if (expiresAtDate <= now) {
      errors.expiresAt = 'expiresAtNotInFuture'
    } else if (values.endDate) {
      const upper = expiresAtForEndDate(values.endDate)
      if (upper !== null && values.expiresAt > upper) {
        errors.expiresAt = 'expiresAtAfterPeriod'
      }
    }
  }

  // noFutureWindow: requires the expansion prerequisites to hold.
  const canExpand =
    values.startDate &&
    values.endDate &&
    !errors.endDate &&
    !errors.period &&
    !errors.weekdays &&
    !errors.timeWindow
  if (canExpand && !errors.expiresAt) {
    const expiresAtDate = new Date(values.expiresAt)
    if (!hasFutureWindow(values, now, expiresAtDate)) {
      errors.timeWindow = 'noFutureWindow'
    }
  }

  return errors
}

/** Build the POST /free-busy-links request body. */
export function toIssueRequest(
  values: IssueFormValues,
  timezone: string,
): CreateFreeBusyLinkRequest {
  const trimmed = values.recipientNote.trim()
  return {
    ...(trimmed ? { recipientNote: trimmed } : {}),
    startDate: values.startDate,
    endDate: values.endDate,
    weekdays: [...values.weekdays].sort((a, b) => a - b),
    startMinute: values.startMinute,
    endMinute: values.endMinute,
    timezone,
    // datetime-local is interpreted as local time; toISOString converts to UTC.
    expiresAt: new Date(values.expiresAt).toISOString(),
  }
}

/**
 * Map order: earlier rows win when multiple codes hit the same field.
 * This order matches the table in the design doc (details §mapIssueDetails).
 */
const DETAIL_MAP: Array<{
  code: string
  field: IssueErrorField
  key: IssueErrorKey
}> = [
  { code: 'NOTE_TOO_LONG', field: 'recipientNote', key: 'noteTooLong' },
  { code: 'START_DATE_PAST', field: 'startDate', key: 'startDatePast' },
  { code: 'END_BEFORE_START', field: 'endDate', key: 'endBeforeStart' },
  { code: 'PERIOD_TOO_LONG', field: 'period', key: 'periodTooLong' },
  { code: 'NO_WEEKDAY_SELECTED', field: 'weekdays', key: 'noWeekday' },
  { code: 'NO_MATCHING_DAY', field: 'weekdays', key: 'noMatchingDay' },
  {
    code: 'INVALID_TIME_WINDOW',
    field: 'timeWindow',
    key: 'invalidTimeWindow',
  },
  { code: 'NO_FUTURE_WINDOW', field: 'timeWindow', key: 'noFutureWindow' },
  {
    code: 'EXPIRES_AT_NOT_IN_FUTURE',
    field: 'expiresAt',
    key: 'expiresAtNotInFuture',
  },
  {
    code: 'EXPIRES_AT_AFTER_PERIOD',
    field: 'expiresAt',
    key: 'expiresAtAfterPeriod',
  },
]

/** Map 400 details to field errors. hasUnmapped is true for INVALID_TIMEZONE, INVALID_WEEKDAYS, and unknown codes. */
export function mapIssueDetails(details: ValidationErrorDetail[] | undefined): {
  fieldErrors: IssueFieldErrors
  hasUnmapped: boolean
} {
  if (!details || details.length === 0) {
    return { fieldErrors: {}, hasUnmapped: false }
  }

  // For each field, keep the mapping with the smallest DETAIL_MAP index
  // (table order prevails over detail-array order).
  const best = new Map<
    IssueErrorField,
    { mapIndex: number; key: IssueErrorKey }
  >()
  let hasUnmapped = false

  for (const d of details) {
    const mapIndex = DETAIL_MAP.findIndex((m) => m.code === d.code)
    if (mapIndex === -1) {
      hasUnmapped = true
      continue
    }
    const { field, key } = DETAIL_MAP[mapIndex]
    const prev = best.get(field)
    if (prev === undefined || mapIndex < prev.mapIndex) {
      best.set(field, { mapIndex, key })
    }
  }

  const fieldErrors: IssueFieldErrors = {}
  for (const [field, { key }] of best) {
    fieldErrors[field as IssueErrorField] = key
  }

  return { fieldErrors, hasUnmapped }
}
