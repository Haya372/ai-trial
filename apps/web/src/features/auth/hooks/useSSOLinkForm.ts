import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { completeSSOLink } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import { toSSOLinkSubmitOutcome } from '../sso'
import { createSSOLinkSchema, type SSOLinkFormValues } from '../types'

export type SSOLinkEnded = 'expired' | 'emailAnotherMethod'
export type SSOLinkServerError =
  'passwordMismatch' | 'passwordOrCodeMismatch' | 'network'
export type SSOLinkNotice = 'twoFactorEnabled'

/** Result of fetching the pending link again after TWO_FACTOR_REQUIRED. */
export type SSOLinkRefetchResult =
  'twoFactorEnabled' | 'twoFactorDisabled' | 'expired' | 'failed'

interface UseSSOLinkFormOptions {
  twoFactorEnabled: boolean
  refetchLink: () => Promise<SSOLinkRefetchResult>
  onLinked: () => void
}

export function useSSOLinkForm({
  twoFactorEnabled,
  refetchLink,
  onLinked,
}: UseSSOLinkFormOptions) {
  const { t } = useTranslation('auth')
  const setUser = useAuthStore((s) => s.setUser)
  const queryClient = useQueryClient()
  const [ended, setEnded] = useState<SSOLinkEnded | null>(null)
  // Kept outside react-hook-form's errors: useRevalidateOnLanguageChange
  // re-runs the zod schema on errored fields, which would replace these
  // server results with the schema's result for the current input.
  const [serverError, setServerError] = useState<SSOLinkServerError | null>(
    null,
  )
  const [notice, setNotice] = useState<SSOLinkNotice | null>(null)
  const schema = useMemo(
    () => createSSOLinkSchema(t, twoFactorEnabled),
    [t, twoFactorEnabled],
  )
  const form = useForm<SSOLinkFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { password: '', code: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (data: SSOLinkFormValues) => {
    setServerError(null)
    setNotice(null)
    let outcome: ReturnType<typeof toSSOLinkSubmitOutcome>
    try {
      outcome = toSSOLinkSubmitOutcome(
        await completeSSOLink(
          twoFactorEnabled
            ? { password: data.password, code: data.code }
            : { password: data.password },
        ),
      )
    } catch {
      outcome = { kind: 'failed' }
    }
    switch (outcome.kind) {
      case 'linked':
        // Same as password login: drop queries fetched while logged out.
        queryClient.clear()
        setUser(outcome.user)
        onLinked()
        return
      case 'passwordMismatch':
        form.setValue('password', '')
        if (twoFactorEnabled) {
          form.setValue('code', '')
          setServerError('passwordOrCodeMismatch')
        } else {
          setServerError('passwordMismatch')
        }
        return
      case 'twoFactorRequired':
        // The password is kept so that only the code has to be entered.
        switch (await refetchLink()) {
          case 'twoFactorEnabled':
            setNotice('twoFactorEnabled')
            return
          case 'twoFactorDisabled':
            // Turned off again in the meantime: submitting again links with
            // the password alone, so there is nothing to report.
            return
          case 'expired':
            setEnded('expired')
            return
          case 'failed':
            setServerError('network')
            return
        }
        return
      case 'expired':
      case 'emailAnotherMethod':
        setEnded(outcome.kind)
        return
      case 'failed':
        setServerError('network')
        return
    }
  }

  const clearServerError = () => setServerError(null)

  return { form, onSubmit, ended, serverError, notice, clearServerError }
}
