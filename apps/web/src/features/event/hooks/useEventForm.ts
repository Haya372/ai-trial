import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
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
import { toCreateEventRequest, toFormValues, toIsoString } from '../utils'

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

type FieldErrorTarget = {
  field: 'tagIds' | 'count' | 'untilDate' | 'repeat'
  messageKey:
    | 'validation.tagNotFound'
    | 'validation.countTooLarge'
    | 'validation.untilDateOutOfRange'
    | 'validation.tooFewOccurrences'
}

// Maps the 400 details the form can point at a field to that field. Errors the
// UI already prevents (pattern, timezone, …) fall through to the toast.
function toFieldError(
  detail: ValidationDetail,
  values: EventFormValues,
): FieldErrorTarget | null {
  const key = `${detail.field}:${detail.code}`
  switch (key) {
    case 'tagIds:NOT_FOUND':
      return { field: 'tagIds', messageKey: 'validation.tagNotFound' }
    case 'recurrence.end.count:OUT_OF_RANGE':
      return { field: 'count', messageKey: 'validation.countTooLarge' }
    case 'recurrence.end.untilDate:OUT_OF_RANGE':
      return {
        field: 'untilDate',
        messageKey: 'validation.untilDateOutOfRange',
      }
    case 'recurrence:TOO_FEW_OCCURRENCES':
      return {
        field: values.endType === 'until_date' ? 'untilDate' : 'repeat',
        messageKey: 'validation.tooFewOccurrences',
      }
    default:
      return null
  }
}

// The fields toFieldError can put a recurrence error from the server on.
const SERVER_JUDGED_FIELDS = ['untilDate', 'count', 'repeat'] as const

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

  const [startAtValue, repeatValue, endTypeValue] = useWatch({
    control: form.control,
    name: ['startAt', 'repeat', 'endType'],
  })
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

  // react-hook-form revalidates only the changed field, so an error that the
  // server judged against the start and the pattern would outlive the change
  // that fixed it. Recheck only the fields that have one, so untouched fields
  // do not show errors before the user fills them in.
  useEffect(() => {
    const erroneous = SERVER_JUDGED_FIELDS.filter(
      (name) => form.getFieldState(name).error,
    )
    if (erroneous.length > 0) form.trigger(erroneous)
    // form is left out because useForm returns the same object every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [startAtValue, repeatValue, endTypeValue])

  // Events added via a share link are read-only, so their tags are never sent.
  const tagsEditable = !(mode === 'edit' && event?.isSubscribed)

  // Takes the submitted values: the form may have changed while the request
  // was in flight, and the error belongs to what the server judged.
  function handleError(data: unknown, values: EventFormValues): boolean {
    const target = validationDetails(data)
      .map((detail) => toFieldError(detail, values))
      .find((found) => found !== null)
    if (!target) return false
    form.setError(target.field, { message: t(target.messageKey) })
    // A selected tag may have been deleted in another tab.
    if (target.field === 'tagIds') {
      queryClient.invalidateQueries({ queryKey: tagsKeys.all })
    }
    return true
  }

  const onSubmit = async (data: EventFormValues) => {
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
      onSuccess: onSaved,
      handleError: (error) => handleError(error, data),
    })
  }

  return {
    form,
    onSubmit,
    tagsEditable,
    recurrenceEditable,
    recurrenceStartAt,
  }
}
