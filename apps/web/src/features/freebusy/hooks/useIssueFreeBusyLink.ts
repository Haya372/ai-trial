import { useEffect, useRef, useState } from 'react'
import type { UseFormReturn } from 'react-hook-form'
import { useForm } from 'react-hook-form'
import type { FreeBusyLinkWithToken } from '../../../api/generated'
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

  // Keep a ref to `now` so the reset effect always uses the latest value
  // without adding `now` to the dependency array (it may be an inline arrow).
  const nowRef = useRef(now)
  nowRef.current = now

  // Reset state whenever the dialog opens.
  useEffect(() => {
    if (!open) return
    form.reset(defaultIssueFormValues(nowRef.current()))
    setFieldErrors({})
    setFormError(null)
    setIsSubmitting(false)
    setIssued(null)
    expiresAtEditedRef.current = false
  }, [open, form])

  // Auto-update expiresAt when endDate changes (unless the user has edited it).
  const endDate = form.watch('endDate')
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
        const data = res.data as {
          details?: Array<{ code: string; field: string; message: string }>
        }
        const { fieldErrors: fe, hasUnmapped } = mapIssueDetails(
          data?.details as never,
        )
        setFieldErrors(fe)
        if (hasUnmapped || !data?.details || data.details.length === 0) {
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
