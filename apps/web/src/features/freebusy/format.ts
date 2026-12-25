import type { TFunction } from 'i18next'
import type { FreeBusyLinkSummary } from '../../api/generated'
import { pad } from '../../lib/dateFormat'

export interface FormattedFreeBusyLink {
  recipientNote: string
  period: string
  weekdays: string
  timeWindow: string
  /** null when the link's time zone is the device's. */
  timeZoneLabel: string | null
  expiresAt: string
  createdAt: string
  /** The browser could not interpret the link's time zone name. */
  timeZoneUnsupported: boolean
}

export function getDeviceTimeZone(): string | undefined {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
}

export function formatMinute(minute: number): string {
  return `${Math.floor(minute / 60)}:${pad(minute % 60)}`
}

function dateTimeFormat(timeZone: string | undefined): Intl.DateTimeFormat {
  return new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    hourCycle: 'h23',
  })
}

function resolveDateTimeFormat(
  linkTimeZone: string,
  deviceTimeZone: string | undefined,
): { format: Intl.DateTimeFormat; unsupported: boolean } {
  try {
    return { format: dateTimeFormat(linkTimeZone), unsupported: false }
  } catch (e) {
    // Browsers ship different tz databases than the server's embedded
    // time/tzdata, so a name the server accepted can still be unknown here
    // (SPEC-015).
    if (!(e instanceof RangeError)) throw e
    return { format: dateTimeFormat(deviceTimeZone), unsupported: true }
  }
}

function formatDateTime(
  format: Intl.DateTimeFormat,
  iso: string,
  t: TFunction<'freebusy'>,
): string {
  const parts = Object.fromEntries(
    format.formatToParts(new Date(iso)).map((p) => [p.type, p.value]),
  )
  return t('dateTime', {
    year: parts.year,
    month: parts.month,
    day: parts.day,
    // hourCycle 'h23' pads the hour to two digits; the spec shows H:mm.
    hour: Number(parts.hour),
    minute: parts.minute,
  })
}

// The period is a local date in the link's time zone; parsing it into a Date
// would shift it by the device's offset.
function formatDate(date: string, t: TFunction<'freebusy'>): string {
  const [year, month, day] = date.split('-').map(Number)
  return t('date', { year, month, day })
}

export function formatFreeBusyLink(
  link: FreeBusyLinkSummary,
  deviceTimeZone: string | undefined,
  t: TFunction<'freebusy'>,
): FormattedFreeBusyLink {
  const { format, unsupported } = resolveDateTimeFormat(
    link.timezone,
    deviceTimeZone,
  )
  return {
    recipientNote: link.recipientNote || t('list.noRecipientNote'),
    period: t('list.period', {
      start: formatDate(link.startDate, t),
      end: formatDate(link.endDate, t),
    }),
    weekdays: link.weekdays
      .map((w) => t(`weekday.${w}` as 'weekday.1'))
      .join(t('weekdaySeparator')),
    timeWindow: t('list.timeWindow', {
      start: formatMinute(link.startMinute),
      end: formatMinute(link.endMinute),
    }),
    timeZoneLabel:
      link.timezone === deviceTimeZone
        ? null
        : t('list.timeZoneLabel', { timeZone: link.timezone }),
    expiresAt: t('list.expiresAt', {
      dateTime: formatDateTime(format, link.expiresAt, t),
    }),
    createdAt: t('list.createdAt', {
      dateTime: formatDateTime(format, link.createdAt, t),
    }),
    timeZoneUnsupported: unsupported,
  }
}
