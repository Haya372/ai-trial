import type { EventDisplayInfo } from '@fullcalendar/react'
import type { ReactElement } from 'react'
import { CalendarEventContent } from './CalendarEventContent'
import type { CalendarEvent } from './types'

export interface RenderEventContentOptions {
  recurringLabel?: string
}

// Shared eventContent renderer for MonthCalendar and WeekCalendar.
// Returns true (FullCalendar default rendering) for plain events. Custom content
// keeps the month view's list-item dot, which the theme draws outside of it.
export function renderEventContent(
  arg: EventDisplayInfo,
  options: RenderEventContentOptions = {},
): ReactElement | true {
  const calendarEvent = arg.event.extendedProps.calendarEvent as
    | CalendarEvent
    | undefined
  const tagColors = calendarEvent?.tagColors
  const hasTags = !!tagColors && tagColors.length > 0
  const isRecurring = calendarEvent?.isRecurring === true
  if (!hasTags && !isRecurring) {
    return true
  }
  return (
    <CalendarEventContent
      timeText={arg.timeText}
      title={arg.event.title}
      tagColors={hasTags ? tagColors : undefined}
      isRecurring={isRecurring || undefined}
      recurringLabel={isRecurring ? options.recurringLabel : undefined}
      timeClass={arg.timeClass}
      titleClass={arg.titleClass}
    />
  )
}
