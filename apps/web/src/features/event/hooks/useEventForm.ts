import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { toast } from '@repo/ui'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type {
  CreateEventRequest,
  EventResponse,
  RecurrenceSpec,
  UpdateEventRequestScope,
} from '../../../api/generated'
import { createEvent, updateEvent } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { hasErrorCode } from '../../../lib/errorMessage'
import { tagsKeys } from '../../../lib/queryKeys'
import {
  deviceTimezone,
  type EditScopeAvailability,
  getEditScopeAvailability,
  getRepeatItems,
  getRepeatOptions,
  isRecurrenceChanged,
  isRecurringEvent,
  monthlyNthCandidates,
  nthRepeatOption,
  type RecurrenceFormValues,
  toRecurrenceFormValues,
  toRecurrenceSpec,
  toZonedDateParts,
} from '../recurrence'
import { runEventMutation } from '../runEventMutation'
import {
  createEventFormSchema,
  type EventFormMode,
  type EventFormValues,
} from '../types'
import {
  getEventErrorMessage,
  getEventFallbackMessage,
  toCreateEventRequest,
  toFormValues,
  toIsoString,
} from '../utils'

// undefined leaves recurrence out of the request; null stops repeating.
function toRequestPayload(
  data: EventFormValues,
  includeTags: boolean,
  recurrence: RecurrenceSpec | null | undefined,
): CreateEventRequest {
  const payload = toCreateEventRequest({
    title: data.title,
    startAt: toIsoString(data.startAt),
    endAt: toIsoString(data.endAt),
    description: data.description,
    location: data.location,
    url: data.url,
  })
  return {
    ...payload,
    ...(includeTags && { tagIds: data.tagIds }),
    ...(recurrence !== undefined && { recurrence }),
  }
}

const NO_SCOPES: EditScopeAvailability = { scopes: [], dateChanged: false }

interface ValidationDetail {
  field: string
  code: string
}

function validationDetails(data: unknown): ValidationDetail[] {
  if (!hasErrorCode(data) || data.code !== 'VALIDATION_ERROR') return []
  return (data as { details?: ValidationDetail[] }).details ?? []
}

type RecurrenceErrorKey =
  | 'validation.countTooLarge'
  | 'validation.untilDateOutOfRange'
  | 'validation.tooFewOccurrences'

// The server judges these against the whole submitted recurrence (start,
// pattern and end together), so they are shown as one message for the
// recurrence settings instead of on a single input whose value alone is fine.
const recurrenceErrorKeys: Record<string, RecurrenceErrorKey> = {
  'recurrence.end.count:OUT_OF_RANGE': 'validation.countTooLarge',
  'recurrence.end.untilDate:OUT_OF_RANGE': 'validation.untilDateOutOfRange',
  'recurrence:TOO_FEW_OCCURRENCES': 'validation.tooFewOccurrences',
}

// The scope dialog only offers the scopes these rules allow, so the first two
// come up only when the client and server disagree (e.g. different tz data).
// The Nth weekday is checked against the edited occurrence's start, but an
// "all" change rebuilds the series from its first occurrence, which the client
// does not know, so the server's verdict is explained here instead.
const scopeErrorKeys = {
  'startAt:DATE_CHANGE_NOT_ALLOWED': 'validation.dateChangeNotAllowed',
  'scope:SCOPE_NOT_ALLOWED': 'validation.scopeNotAllowed',
  'recurrence.pattern.monthlyNth:INVALID_FORMAT':
    'validation.repeatNotOnFirstOccurrence',
} as const satisfies Record<string, string>

const RECURRENCE_FIELDS = ['repeat', 'endType', 'untilDate', 'count'] as const

function useRecurrenceStartAt(startAt: string): Date {
  const [lastValid, setLastValid] = useState(() => new Date(startAt))
  const parsed = new Date(startAt)
  // While the start field is empty or half-typed, keep the options of the
  // last valid start instead of collapsing them.
  if (
    Number.isFinite(parsed.getTime()) &&
    parsed.getTime() !== lastValid.getTime()
  ) {
    setLastValid(parsed)
    return parsed
  }
  return lastValid
}

export function useEventForm(
  open: boolean,
  mode: EventFormMode,
  event: EventResponse | null,
  initialStart: Date | null | undefined,
  onSaved: () => void,
) {
  const { t } = useTranslation(['event', 'common'])
  const queryClient = useQueryClient()
  // Editing an occurrence of a series works in the series' timezone: the
  // backend compares the timezone as part of the rule, and keeps every
  // occurrence on its date there.
  const series =
    mode === 'edit' && event && isRecurringEvent(event)
      ? event.recurringSeries
      : null
  const recurrenceTimezone = series?.timezone ?? deviceTimezone()
  const initialRecurrence = useMemo(
    () => (series ? toRecurrenceFormValues(series) : null),
    [series],
  )
  const schema = useMemo(
    () => createEventFormSchema(t, { recurrenceTimezone, initialRecurrence }),
    [t, recurrenceTimezone, initialRecurrence],
  )
  const form = useForm<EventFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: toFormValues(event, initialStart),
  })

  // open のたびにリセットする。event/mode が前回と同じ組み合わせで
  // 再オープンされた場合でも入力途中の値を破棄するため、
  // event/mode ではなく open のみを依存にし、値は Effect Event で読む。
  const resetForm = useEffectEvent(() => {
    form.reset(toFormValues(event, initialStart))
  })
  useEffect(() => {
    if (open) resetForm()
  }, [open])

  useRevalidateOnLanguageChange(form)

  const startAtValue = useWatch({ control: form.control, name: 'startAt' })
  const recurrenceStartAt = useRecurrenceStartAt(startAtValue)
  // Events added via a share link are read-only, so their tags and recurrence
  // are never sent.
  const tagsEditable = !(mode === 'edit' && event?.isSubscribed)
  const recurrenceEditable = tagsEditable

  const [repeat, endType, untilDate, count] = useWatch({
    control: form.control,
    name: RECURRENCE_FIELDS,
  })
  const keepsSeriesRule = (values: RecurrenceFormValues) =>
    initialRecurrence !== null &&
    !isRecurrenceChanged(values, initialRecurrence)
  const currentParts = toZonedDateParts(
    recurrenceStartAt.toISOString(),
    recurrenceTimezone,
  )
  // The series' own pattern stays selectable even when the occurrence moves
  // off its weekday, so the user can always go back to an unchanged rule.
  // Its label shows the series as it is until the rule changes; after that
  // the server computes from the new start, and so does the label.
  const keepsRule = keepsSeriesRule({ repeat, endType, untilDate, count })
  const repeatItems = getRepeatItems(
    currentParts,
    initialRecurrence && event
      ? {
          option: initialRecurrence.repeat,
          parts: keepsRule
            ? toZonedDateParts(event.startAt, recurrenceTimezone)
            : currentParts,
        }
      : null,
    t,
  )

  const keepRepeatOnStart = useEffectEvent(
    (startTime: number, timezone: string) => {
      // Replacing the series' own pattern would count as a recurrence change
      // and rule out "this event only", which is how an occurrence is moved.
      if (keepsSeriesRule(form.getValues())) return
      const parts = toZonedDateParts(
        new Date(startTime).toISOString(),
        timezone,
      )
      if (getRepeatOptions(parts).includes(form.getValues('repeat'))) return
      // Only a monthly_nth_* option can drop out; move to the nth the new
      // start date falls on so the pattern stays "monthly by weekday".
      const [nth] = monthlyNthCandidates(parts)
      form.setValue('repeat', nthRepeatOption(nth))
    },
  )
  // Keyed on the time, not the Date, so it runs only when the start moves.
  const recurrenceStartTime = recurrenceStartAt.getTime()
  useEffect(() => {
    keepRepeatOnStart(recurrenceStartTime, recurrenceTimezone)
  }, [recurrenceStartTime, recurrenceTimezone])

  const [recurrenceErrorKey, setRecurrenceErrorKey] =
    useState<RecurrenceErrorKey | null>(null)

  // Holds the validated values while the scope dialog is open.
  const [scopeValues, setScopeValues] = useState<EventFormValues | null>(null)
  const [pendingScope, setPendingScope] =
    useState<UpdateEventRequestScope | null>(null)
  const [scopeError, setScopeError] = useState<string | null>(null)

  // Cleared on close rather than on open: the content is not rendered while
  // closed, so the first render after reopening never shows the old message.
  // Adjusted during render instead of in an effect to avoid an extra render.
  const [prevOpen, setPrevOpen] = useState(open)
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (!open) {
      setRecurrenceErrorKey(null)
      setScopeValues(null)
      setScopeError(null)
    }
  }

  // Bumped on every close so a response to a submit made before the form was
  // closed can tell that the form now on screen is not the one it came from.
  const sessionRef = useRef(0)
  useEffect(() => {
    if (!open) sessionRef.current += 1
  }, [open])

  const openEditIdRef = useRef<string | null>(null)
  useEffect(() => {
    openEditIdRef.current = open && mode === 'edit' ? (event?.id ?? null) : null
  }, [open, mode, event])

  // Captures the form a save was submitted from.
  function startSave() {
    const session = sessionRef.current
    const savedId = mode === 'edit' ? event?.id : undefined
    const isStale = () => sessionRef.current !== session
    return {
      isStale,
      // The event was saved even though the form was closed, so the list is
      // still refreshed and the toast still tells the user it was saved.
      // A reopened edit form for the same event was filled from the event as
      // it was before this save, so it is closed rather than left to
      // overwrite the save with those old values.
      shouldClose: () => !isStale() || openEditIdRef.current === savedId,
    }
  }

  // Shows the errors that belong to a form field next to it and returns their
  // message, or null when the error is not about a field.
  function showFieldError(data: unknown): string | null {
    const keys = validationDetails(data).map((d) => `${d.field}:${d.code}`)
    if (keys.includes('tagIds:NOT_FOUND')) {
      form.setError('tagIds', { message: t('validation.tagNotFound') })
      // A selected tag may have been deleted in another tab.
      queryClient.invalidateQueries({ queryKey: tagsKeys.all })
      return t('validation.tagNotFound')
    }
    const key = keys.map((k) => recurrenceErrorKeys[k]).find(Boolean)
    if (!key) return null
    setRecurrenceErrorKey(key)
    return t(key)
  }

  // For an error that arrives after the form was closed: it belongs to a
  // discarded form and must not mark the reopened one. The default toast
  // still reports the failure, except for a validation error, whose "check
  // your input" message has no input left to point at.
  function handleStaleError(data: unknown): boolean {
    const keys = validationDetails(data).map((d) => `${d.field}:${d.code}`)
    if (keys.includes('tagIds:NOT_FOUND')) {
      queryClient.invalidateQueries({ queryKey: tagsKeys.all })
    }
    if (!hasErrorCode(data) || data.code !== 'VALIDATION_ERROR') return false
    toast.error(getEventFallbackMessage(mode, t))
    return true
  }

  function scopeErrorMessage(data: unknown): string {
    const fieldMessage = showFieldError(data)
    if (fieldMessage) return fieldMessage
    const scopeKey = validationDetails(data)
      .map(
        (d) =>
          scopeErrorKeys[`${d.field}:${d.code}` as keyof typeof scopeErrorKeys],
      )
      .find(Boolean)
    return scopeKey ? t(scopeKey) : getEventErrorMessage(data, 'edit', t)
  }

  function recurrenceForRequest(
    data: EventFormValues,
  ): RecurrenceSpec | null | undefined {
    if (!recurrenceEditable) return undefined
    if (!series) return toRecurrenceSpec(data, deviceTimezone()) ?? undefined
    if (data.repeat === 'none') return null
    if (keepsSeriesRule(data)) return undefined
    return toRecurrenceSpec(data, series.timezone)
  }

  const onSubmit = async (data: EventFormValues) => {
    if (series) {
      setScopeError(null)
      setScopeValues(data)
      return
    }
    const save = startSave()
    setRecurrenceErrorKey(null)
    const recurrence = recurrenceForRequest(data)
    const payload = toRequestPayload(data, tagsEditable, recurrence)
    let request: ReturnType<typeof createEvent> | ReturnType<typeof updateEvent>
    if (mode === 'create') {
      request = createEvent(payload)
    } else {
      if (!event) return
      // Turning a one-off event into a series skips the scope dialog.
      request = updateEvent(event.id, {
        ...payload,
        ...(recurrence && { scope: 'single' }),
      })
    }
    await runEventMutation({
      queryClient,
      request,
      expectedStatus: mode === 'create' ? 201 : 200,
      mode,
      successMessage:
        mode === 'create' ? t('toast.createSuccess') : t('toast.updateSuccess'),
      t,
      onSuccess: () => {
        if (save.shouldClose()) onSaved()
      },
      handleError: (error) =>
        save.isStale()
          ? handleStaleError(error)
          : showFieldError(error) !== null,
    })
  }

  const onSelectScope = async (scope: UpdateEventRequestScope) => {
    if (!scopeValues || !event) return
    const save = startSave()
    setScopeError(null)
    setRecurrenceErrorKey(null)
    setPendingScope(scope)
    const payload = toRequestPayload(
      scopeValues,
      tagsEditable,
      recurrenceForRequest(scopeValues),
    )
    await runEventMutation({
      queryClient,
      request: updateEvent(event.id, { ...payload, scope }),
      expectedStatus: 200,
      mode: 'edit',
      successMessage: t('toast.updateSuccess'),
      t,
      onSuccess: () => {
        if (!save.isStale()) setScopeValues(null)
        if (save.shouldClose()) onSaved()
      },
      // SPEC-009: every error stays inside the open scope dialog.
      handleError: (data) => {
        if (save.isStale()) return handleStaleError(data)
        setScopeError(scopeErrorMessage(data))
        return true
      },
    })
    setPendingScope(null)
  }

  return {
    form,
    onSubmit,
    tagsEditable,
    recurrenceEditable,
    repeatItems,
    recurrenceError: recurrenceErrorKey ? t(recurrenceErrorKey) : null,
    scopeDialog: {
      open: scopeValues !== null,
      availability:
        scopeValues && event && initialRecurrence
          ? getEditScopeAvailability({
              values: scopeValues,
              initial: initialRecurrence,
              originalStartAt: event.startAt,
              timezone: recurrenceTimezone,
            })
          : NO_SCOPES,
      pendingScope,
      errorMessage: scopeError,
      onSelect: onSelectScope,
      onOpenChange: (nextOpen: boolean) => {
        if (!nextOpen) setScopeValues(null)
      },
    },
  }
}
