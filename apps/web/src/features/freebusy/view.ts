import type { TFunction } from 'i18next'
import type {
  FreeBusySlotStatus,
  FreeBusyViewResponse,
} from '../../api/generated'
import { pad } from '../../lib/dateFormat'

interface FreeBusyViewSlot {
  key: string
  timeRange: string
  status: FreeBusySlotStatus
}

export interface FreeBusyViewDay {
  key: string
  heading: string
  slots: FreeBusyViewSlot[]
}

export interface FreeBusyView {
  /**
   * The browser could not interpret the link's time zone name, so days and
   * times are in the device's time zone instead.
   */
  timeZoneUnsupported: boolean
  days: FreeBusyViewDay[]
}

const END_OF_DAY = '24:00'

function timeFormat(timeZone: string | undefined): Intl.DateTimeFormat {
  return new Intl.DateTimeFormat('en-US', {
    timeZone,
    hour: 'numeric',
    minute: '2-digit',
    hourCycle: 'h23',
  })
}

function formatTime(format: Intl.DateTimeFormat, date: Date): string {
  const parts = Object.fromEntries(
    format.formatToParts(date).map((p) => [p.type, p.value]),
  )
  // hourCycle 'h23' pads the hour to two digits; the spec shows H:mm.
  return `${Number(parts.hour)}:${parts.minute}`
}

function dayHeading(
  month: number,
  day: number,
  weekday: number,
  t: TFunction<'freebusy'>,
): string {
  // getDay() and getUTCDay() count Sunday as 0; the weekday labels run 1 (Mon)–7 (Sun).
  const label = t(`weekday.${weekday === 0 ? 7 : weekday}` as 'weekday.1')
  return t('view.dayHeading', { month, day, weekday: label })
}

function buildInLinkTimeZone(
  response: FreeBusyViewResponse,
  format: Intl.DateTimeFormat,
  t: TFunction<'freebusy'>,
): FreeBusyViewDay[] {
  return response.days.map((day) => {
    const [year, month, date] = day.date.split('-').map(Number)
    // days[].date is a local date of the link's time zone; reading it in the
    // device's time zone could shift the weekday.
    const weekday = new Date(Date.UTC(year, month - 1, date)).getUTCDay()
    return {
      key: day.date,
      heading: dayHeading(month, date, weekday, t),
      slots: day.slots.map((slot, i) => {
        // The server trims only the start of a day's slots, so the last slot
        // ends where the window ends. When that is 24:00, formatting the end
        // would show 0:00, or 1:00 when DST skips the next midnight (SPEC-015).
        const end =
          response.endMinute === 1440 && i === day.slots.length - 1
            ? END_OF_DAY
            : formatTime(format, new Date(slot.endAt))
        return {
          key: slot.startAt,
          timeRange: t('view.timeRange', {
            start: formatTime(format, new Date(slot.startAt)),
            end,
          }),
          status: slot.status,
        }
      }),
    }
  })
}

function localDateKey(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

function nextLocalMidnight(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + 1)
}

// days[].date and endMinute are local to the link's time zone; using them with
// times shown in the device's time zone would mislabel days and the 24:00 end
// (SPEC-015).
function buildInDeviceTimeZone(
  response: FreeBusyViewResponse,
  t: TFunction<'freebusy'>,
): FreeBusyViewDay[] {
  const format = timeFormat(undefined)
  const days = new Map<string, FreeBusyViewDay>()

  for (const slot of response.days.flatMap((d) => d.slots)) {
    let start = new Date(slot.startAt)
    const end = new Date(slot.endAt)
    while (start < end) {
      const midnight = nextLocalMidnight(start)
      const pieceEnd = midnight < end ? midnight : end
      const key = localDateKey(start)
      let day = days.get(key)
      if (!day) {
        day = {
          key,
          heading: dayHeading(
            start.getMonth() + 1,
            start.getDate(),
            start.getDay(),
            t,
          ),
          slots: [],
        }
        days.set(key, day)
      }
      day.slots.push({
        key: start.toISOString(),
        timeRange: t('view.timeRange', {
          start: formatTime(format, start),
          end:
            pieceEnd.getTime() === midnight.getTime()
              ? END_OF_DAY
              : formatTime(format, pieceEnd),
        }),
        status: slot.status,
      })
      start = pieceEnd
    }
  }

  return [...days.values()]
}

export function buildFreeBusyView(
  response: FreeBusyViewResponse,
  t: TFunction<'freebusy'>,
): FreeBusyView {
  let format: Intl.DateTimeFormat
  try {
    format = timeFormat(response.timezone)
  } catch (e) {
    // Browsers ship different tz databases than the server's embedded
    // time/tzdata, so a name the server accepted can still be unknown here.
    if (!(e instanceof RangeError)) throw e
    return {
      timeZoneUnsupported: true,
      days: buildInDeviceTimeZone(response, t),
    }
  }
  return {
    timeZoneUnsupported: false,
    days: buildInLinkTimeZone(response, format, t),
  }
}
