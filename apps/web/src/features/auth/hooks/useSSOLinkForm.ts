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
export type SSOLinkServerError = 'passwordMismatch' | 'network'

export function useSSOLinkForm(onLinked: () => void) {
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
  const schema = useMemo(() => createSSOLinkSchema(t), [t])
  const form = useForm<SSOLinkFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { password: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (data: SSOLinkFormValues) => {
    setServerError(null)
    let outcome: ReturnType<typeof toSSOLinkSubmitOutcome>
    try {
      outcome = toSSOLinkSubmitOutcome(
        await completeSSOLink({ password: data.password }),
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
        setServerError('passwordMismatch')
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

  return { form, onSubmit, ended, serverError, clearServerError }
}
