import { useEffect, useMemo, useRef, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { completeTwoFactorLogin } from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import {
  type TwoFactorLoginMethod,
  toTwoFactorLoginOutcome,
} from '../twoFactorLogin'
import {
  createTwoFactorLoginSchema,
  type TwoFactorLoginFormValues,
} from '../types'

export type TwoFactorLoginServerError = 'mismatch' | 'network'

interface UseTwoFactorLoginFormOptions {
  onSuccess: () => void
  onExpired: () => void
}

export function useTwoFactorLoginForm({
  onSuccess,
  onExpired,
}: UseTwoFactorLoginFormOptions) {
  const { t } = useTranslation('auth')
  const setUser = useAuthStore((s) => s.setUser)
  const queryClient = useQueryClient()
  const [method, setMethod] = useState<TwoFactorLoginMethod>('authenticator')
  // Kept outside react-hook-form's errors: useRevalidateOnLanguageChange
  // re-runs the zod schema on errored fields, which would replace these
  // server results with the schema's result for the current input.
  const [serverError, setServerError] =
    useState<TwoFactorLoginServerError | null>(null)
  const schema = useMemo(
    () => createTwoFactorLoginSchema(t, method),
    [t, method],
  )
  const form = useForm<TwoFactorLoginFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { code: '' },
  })

  useRevalidateOnLanguageChange(form)

  // The request keeps running after the user leaves (the back link or the
  // browser's back button); its result must not log in or navigate from a
  // screen the user has already left.
  const isMountedRef = useRef(false)
  useEffect(() => {
    isMountedRef.current = true
    return () => {
      isMountedRef.current = false
    }
  }, [])

  const toggleMethod = () => {
    setMethod((prev) =>
      prev === 'authenticator' ? 'recovery' : 'authenticator',
    )
    form.reset({ code: '' })
    setServerError(null)
  }

  const clearServerError = () => setServerError(null)

  const onSubmit = async (data: TwoFactorLoginFormValues) => {
    setServerError(null)
    let outcome: ReturnType<typeof toTwoFactorLoginOutcome>
    try {
      const request =
        method === 'authenticator'
          ? { code: data.code.trim() }
          : { recoveryCode: data.code.trim() }
      outcome = toTwoFactorLoginOutcome(await completeTwoFactorLogin(request))
    } catch {
      outcome = { kind: 'failed' }
    }
    if (!isMountedRef.current) {
      return
    }
    switch (outcome.kind) {
      case 'loggedIn': {
        // Drop queries fetched while logged out (same reason as useLoginForm).
        queryClient.clear()
        setUser(outcome.user)
        if (outcome.recoveryCodeRemaining !== undefined) {
          if (outcome.recoveryCodeRemaining > 0) {
            toast.success(
              t('login.twoFactor.toastRecoveryRemaining', {
                count: outcome.recoveryCodeRemaining,
              }),
            )
          } else {
            toast.success(t('login.twoFactor.toastRecoveryExhausted'))
          }
        }
        onSuccess()
        return
      }
      case 'mismatch':
        form.setValue('code', '')
        setServerError('mismatch')
        return
      case 'expired':
        onExpired()
        return
      case 'failed':
        setServerError('network')
        return
    }
  }

  return { form, method, toggleMethod, onSubmit, serverError, clearServerError }
}
