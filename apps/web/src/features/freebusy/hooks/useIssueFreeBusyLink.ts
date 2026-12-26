import { useEffect, useEffectEvent, useRef, useState } from 'react'
import type { UseFormReturn } from 'react-hook-form'
import { useForm, useWatch } from 'react-hook-form'
import type {
  FreeBusyLinkWithToken,
  ValidationErrorDetail,
} from '../../../api/generated'
import { issueFreeBusyLink } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { getDeviceTimeZone } from '../format'
import {
  defaultIssueFormValues,
  expiresAtForEndDate,
  mapIssueDetails,
  toIssueRequest,
  validateIssueForm,
  type IssueFieldErrors,
  type IssueFormValues,
} from '../issueForm'

export function useIssueFreeBusyLink(params: {
  open: boolean
  onUnauthorized: () => void
  now?: () => Date
}): {
  form: UseFormReturn<IssueFormValues>
  fieldErrors: IssueFieldErrors
  formError: 'timezoneUnavailable' | 'validation' | 'server' | null
  isSubmitting: boolean
  issued: { link: FreeBusyLinkWithToken; fullUrl: string } | null
  onSubmit: () => Promise<void>
  onExpiresAtEdited: () => void
} {
  const { open, onUnauthorized, now = () => new Date() } = params
  const clearUser = useAuthStore((s) => s.clearUser)

  const form = useForm<IssueFormValues>({
    defaultValues: defaultIssueFormValues(now()),
  })

  const [fieldErrors, setFieldErrors] = useState<IssueFieldErrors>({})
  const [formError, setFormError] = useState<
    'timezoneUnavailable' | 'validation' | 'server' | null
  >(null)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [issued, setIssued] = useState<{
    link: FreeBusyLinkWithToken
    fullUrl: string
  } | null>(null)

  // Track whether the user has manually edited the expiresAt field.
  const expiresAtEditedRef = useRef(false)

  // Discard the previous visit's errors and result on open. Adjusting state
  // during render avoids the extra render a setState in an effect causes.
  const [prevOpen, setPrevOpen] = useState(open)
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) {
      setFieldErrors({})
      setFormError(null)
      setIsSubmitting(false)
      setIssued(null)
    }
  }

  // `now` is read as an Effect Event so an inline arrow does not rerun the reset.
  const resetForm = useEffectEvent(() => {
    form.reset(defaultIssueFormValues(now()))
    expiresAtEditedRef.current = false
  })
  useEffect(() => {
    if (open) resetForm()
  }, [open])

  // Auto-update expiresAt when endDate changes (unless the user has edited it).
  const endDate = useWatch({ control: form.control, name: 'endDate' })
  useEffect(() => {
    if (expiresAtEditedRef.current) return
    const newExpiresAt = expiresAtForEndDate(endDate)
    if (newExpiresAt !== null) {
      form.setValue('expiresAt', newExpiresAt)
    }
  }, [endDate, form])

  function onExpiresAtEdited() {
    expiresAtEditedRef.current = true
  }

  async function onSubmit() {
    setFieldErrors({})
    setFormError(null)

    const currentNow = now()
    const values = form.getValues()

    // Client-side validation
    const errors = validateIssueForm(values, currentNow)
    if (Object.keys(errors).length > 0) {
      setFieldErrors(errors)
      return
    }

    // Timezone check
    const timezone = getDeviceTimeZone()
    if (timezone === undefined) {
      setFormError('timezoneUnavailable')
      return
    }

    setIsSubmitting(true)
    try {
      const res = await issueFreeBusyLink(toIssueRequest(values, timezone))

      if (res.status === 201) {
        const link = res.data
        setIssued({
          link,
          fullUrl: window.location.origin + link.url,
        })
        return
      }

      if (res.status === 401) {
        clearUser()
        onUnauthorized()
        return
      }

      if (res.status === 400) {
        // The schema marks details as required, but a 400 for a body that
        // cannot be decoded comes without it (SPEC-015).
        const details: ValidationErrorDetail[] | undefined = res.data?.details
        const { fieldErrors: fe, hasUnmapped } = mapIssueDetails(details)
        setFieldErrors(fe)
        if (hasUnmapped || !details || details.length === 0) {
          setFormError('validation')
        }
        return
      }

      if (res.status === 413) {
        // D3: treat as validation error (SPEC-015 has no specific details for this)
        setFormError('validation')
        return
      }

      setFormError('server')
    } catch {
      setFormError('server')
    } finally {
      setIsSubmitting(false)
    }
  }

  return {
    form,
    fieldErrors,
    formError,
    isSubmitting,
    issued,
    onSubmit,
    onExpiresAtEdited,
  }
}
