import type { TFunction } from 'i18next'
import { z } from 'zod'
import type { EventResponse } from '../../api/generated'
import { EVENT_TAG_LIMIT } from '../tag/types'
import {
  deviceTimezone,
  getRepeatOptions,
  isRecurrenceChanged,
  localValueToZonedParts,
  RECURRENCE_END_TYPES,
  type RecurrenceFormValues,
  REPEAT_OPTIONS,
  spanLimitDate,
  toDateString,
} from './recurrence'

const COUNT_PATTERN = /^\d+$/
const DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/
const MIN_RECURRENCE_COUNT = 2

export interface EventFormSchemaOptions {
  // The timezone the series is computed in: the series' own when editing one
  // of its occurrences, the device's otherwise.
  recurrenceTimezone: string
  // The series' settings when editing one of its occurrences, otherwise null.
  initialRecurrence: RecurrenceFormValues | null
}

export function createEventFormSchema(
  t: TFunction<'event'>,
  options: EventFormSchemaOptions = {
    recurrenceTimezone: deviceTimezone(),
    initialRecurrence: null,
  },
) {
  return z
    .object({
      title: z.string().min(1, t('validation.titleRequired')),
      startAt: z.string().min(1, t('validation.startAtRequired')),
      endAt: z.string().min(1, t('validation.endAtRequired')),
      description: z.string().optional(),
      location: z.string().optional(),
      url: z.string().optional(),
      tagIds: z
        .array(z.string())
        .max(
          EVENT_TAG_LIMIT,
          t('validation.tooManyTags', { max: EVENT_TAG_LIMIT }),
        ),
      repeat: z.enum(REPEAT_OPTIONS),
      endType: z.enum(RECURRENCE_END_TYPES),
      untilDate: z.string(),
      count: z.string(),
    })
    .refine((data) => new Date(data.endAt) > new Date(data.startAt), {
      message: t('validation.endAtAfterStart'),
      path: ['endAt'],
    })
    .superRefine((data, ctx) => {
      if (data.repeat === 'none') return
      // The series' unchanged settings are not sent, and a series that took
      // over the remaining count can legitimately have a count of 1.
      if (
        options.initialRecurrence &&
        !isRecurrenceChanged(data, options.initialRecurrence)
      ) {
        return
      }
      const issue = (path: 'repeat' | 'untilDate' | 'count', message: string) =>
        ctx.addIssue({ code: 'custom', path: [path], message })
      // The API rejects an Nth weekday the start date does not fall on. The
      // create form re-picks it when the start moves, but editing a series
      // keeps the series' pattern selectable after the occurrence moves to
      // another week, so it is checked for every form, not only that case.
      const startParts = localValueToZonedParts(
        data.startAt,
        options.recurrenceTimezone,
      )
      if (startParts && !getRepeatOptions(startParts).includes(data.repeat)) {
        issue('repeat', t('validation.repeatNotOnStartDate'))
      }
      if (data.endType === 'until_date') {
        // The backend checks the end date against the start date in the
        // series timezone, which differs from device local time when editing
        // a series created elsewhere.
        const startDate = startParts ? toDateString(startParts) : ''
        // Zod still runs this after a startAt error. Without a start date
        // there is no range to check, and startAt shows its own error. A year
        // beyond 4 digits also fails the pattern and is left to the server.
        const hasStartDate = DATE_PATTERN.test(startDate)
        if (!data.untilDate) {
          issue('untilDate', t('validation.untilDateRequired'))
        } else if (hasStartDate && data.untilDate < startDate) {
          issue('untilDate', t('validation.untilDateBeforeStart'))
        } else if (hasStartDate && data.untilDate > spanLimitDate(startDate)) {
          issue('untilDate', t('validation.untilDateTooFar'))
        }
      }
      if (data.endType === 'count') {
        if (!data.count) {
          issue('count', t('validation.countRequired'))
        } else if (
          !COUNT_PATTERN.test(data.count) ||
          Number(data.count) < MIN_RECURRENCE_COUNT
        ) {
          issue('count', t('validation.countTooSmall'))
        }
      }
    })
}

export type EventFormValues = z.infer<ReturnType<typeof createEventFormSchema>>
export type EventFormMode = 'create' | 'edit'

export function createQuickRegistrationSchema(t: TFunction<'event'>) {
  return z.object({
    title: z.string().min(1, t('validation.titleRequired')),
  })
}

export type QuickRegistrationValues = z.infer<
  ReturnType<typeof createQuickRegistrationSchema>
>

export function createShareLinkFormSchema(
  t: TFunction<'eventshare'>,
  event: EventResponse | null,
) {
  return z
    .object({
      expiresAt: z.string().min(1, t('validation.expiresAtRequired')),
    })
    .refine((data) => Number.isFinite(new Date(data.expiresAt).getTime()), {
      message: t('validation.expiresAtRequired'),
      path: ['expiresAt'],
    })
    .refine((data) => new Date(data.expiresAt).getTime() > Date.now(), {
      message: t('validation.expiresAtInFuture'),
      path: ['expiresAt'],
    })
    .refine(
      (data) => !event || new Date(data.expiresAt) >= new Date(event.startAt),
      { message: t('validation.expiresAtAfterStart'), path: ['expiresAt'] },
    )
}

export type ShareLinkFormValues = z.infer<
  ReturnType<typeof createShareLinkFormSchema>
>
