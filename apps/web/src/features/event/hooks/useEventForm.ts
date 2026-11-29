import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from '@repo/ui'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { CreateEventRequest, EventResponse } from '../../../api/generated'
import { createEvent, updateEvent } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { hasErrorCode } from '../../../lib/errorMessage'
import { tagsKeys } from '../../../lib/queryKeys'
import {
  getRepeatOptions,
  monthlyNthCandidates,
  nthRepeatOption,
  toRecurrenceSpec,
} from '../recurrence'
import { runEventMutation } from '../runEventMutation'
import {
  createEventFormSchema,
  type EventFormMode,
  type EventFormValues,
} from '../types'
import {
  getEventFallbackMessage,
  toCreateEventRequest,
  toFormValues,
  toIsoString,
} from '../utils'

function toRequestPayload(
  data: EventFormValues,
  includeTags: boolean,
  includeRecurrence: boolean,
): CreateEventRequest {
  const payload = toCreateEventRequest({
    title: data.title,
    startAt: toIsoString(data.startAt),
    endAt: toIsoString(data.endAt),
    description: data.description,
    location: data.location,
    url: data.url,
  })
  const recurrence = includeRecurrence
    ? toRecurrenceSpec(data, Intl.DateTimeFormat().resolvedOptions().timeZone)
    : null
  return {
    ...payload,
    ...(includeTags && { tagIds: data.tagIds }),
    ...(recurrence && { recurrence }),
  }
}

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
  const schema = useMemo(() => createEventFormSchema(t), [t])
  const form = useForm<EventFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: toFormValues(event, initialStart),
  })

  useEffect(() => {
    // open のたびにリセットする。event/mode が前回と同じ組み合わせで
    // 再オープンされた場合でも入力途中の値を破棄するため、
    // event/mode ではなく open のみを依存にする。
    if (open) form.reset(toFormValues(event, initialStart))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  useRevalidateOnLanguageChange(form)

  const startAtValue = useWatch({ control: form.control, name: 'startAt' })
  const recurrenceStartAt = useRecurrenceStartAt(startAtValue)
  const recurrenceEditable = mode === 'create'

  useEffect(() => {
    const repeat = form.getValues('repeat')
    if (getRepeatOptions(recurrenceStartAt).includes(repeat)) return
    // Only a monthly_nth_* option can drop out; move to the nth the new start
    // date falls on so the pattern stays "monthly by weekday".
    const [nth] = monthlyNthCandidates(recurrenceStartAt)
    form.setValue('repeat', nthRepeatOption(nth))
    // Keyed on the time, not the Date, so it runs only when the start moves;
    // form is left out because useForm returns the same object every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [recurrenceStartAt.getTime()])

  // Events added via a share link are read-only, so their tags are never sent.
  const tagsEditable = !(mode === 'edit' && event?.isSubscribed)

  const [recurrenceErrorKey, setRecurrenceErrorKey] =
    useState<RecurrenceErrorKey | null>(null)

  // Cleared on close rather than on open: the content is not rendered while
  // closed, so the first render after reopening never shows the old message.
  useEffect(() => {
    if (!open) setRecurrenceErrorKey(null)
  }, [open])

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

  // `stale` is true when the form was closed after the submit: the error then
  // belongs to a discarded form and must not mark the reopened one. The
  // default toast still reports the failure, except for a validation error,
  // whose "check your input" message has no input left to point at.
  function handleError(data: unknown, stale: boolean): boolean {
    const keys = validationDetails(data).map((d) => `${d.field}:${d.code}`)
    if (keys.includes('tagIds:NOT_FOUND')) {
      // A selected tag may have been deleted in another tab.
      queryClient.invalidateQueries({ queryKey: tagsKeys.all })
    }
    if (stale) {
      if (!hasErrorCode(data) || data.code !== 'VALIDATION_ERROR') return false
      toast.error(getEventFallbackMessage(mode, t))
      return true
    }
    if (keys.includes('tagIds:NOT_FOUND')) {
      form.setError('tagIds', { message: t('validation.tagNotFound') })
      return true
    }
    const key = keys.map((k) => recurrenceErrorKeys[k]).find(Boolean)
    if (!key) return false
    setRecurrenceErrorKey(key)
    return true
  }

  const onSubmit = async (data: EventFormValues) => {
    const session = sessionRef.current
    const isStale = () => sessionRef.current !== session
    const savedId = mode === 'edit' ? event?.id : undefined
    setRecurrenceErrorKey(null)
    const payload = toRequestPayload(data, tagsEditable, recurrenceEditable)
    let request: ReturnType<typeof createEvent> | ReturnType<typeof updateEvent>
    if (mode === 'create') {
      request = createEvent(payload)
    } else {
      if (!event) return
      request = updateEvent(event.id, payload)
    }
    await runEventMutation({
      queryClient,
      request,
      expectedStatus: mode === 'create' ? 201 : 200,
      mode,
      successMessage:
        mode === 'create' ? t('toast.createSuccess') : t('toast.updateSuccess'),
      t,
      // The event was saved even though the form was closed, so the list is
      // still refreshed and the toast still tells the user it was saved.
      // A reopened edit form for the same event was filled from the event as
      // it was before this save, so it is closed rather than left to
      // overwrite the save with those old values.
      onSuccess: () => {
        if (!isStale() || openEditIdRef.current === savedId) onSaved()
      },
      handleError: (error) => handleError(error, isStale()),
    })
  }

  return {
    form,
    onSubmit,
    tagsEditable,
    recurrenceEditable,
    recurrenceStartAt,
    recurrenceError: recurrenceErrorKey ? t(recurrenceErrorKey) : null,
  }
}
