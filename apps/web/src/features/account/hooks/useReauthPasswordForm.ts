import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  PasswordNotSetErrorResponseDetailsItemCode,
  reauthenticateWithPassword,
  ValidationErrorDetailCode,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'

export type ReauthPasswordServerError = 'passwordMismatch' | 'network'

interface ReauthPasswordCallbacks {
  onReauthenticated: () => void
  onPasswordNotSet: () => void
  onUnauthorized: () => void
}

function createReauthPasswordSchema(t: TFunction<'account'>) {
  return z.object({
    password: z.string().min(1, t('reauth.password.required')),
  })
}

type ReauthPasswordFormValues = z.infer<
  ReturnType<typeof createReauthPasswordSchema>
>

export function useReauthPasswordForm({
  onReauthenticated,
  onPasswordNotSet,
  onUnauthorized,
}: ReauthPasswordCallbacks) {
  const { t } = useTranslation('account')
  const clearUser = useAuthStore((s) => s.clearUser)
  // Kept outside react-hook-form's errors: useRevalidateOnLanguageChange
  // re-runs the zod schema on errored fields, which would replace these
  // server results with the schema's result for the current input.
  const [serverError, setServerError] =
    useState<ReauthPasswordServerError | null>(null)
  const schema = useMemo(() => createReauthPasswordSchema(t), [t])
  const form = useForm<ReauthPasswordFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { password: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async ({ password }: ReauthPasswordFormValues) => {
    setServerError(null)
    let res: Awaited<ReturnType<typeof reauthenticateWithPassword>>
    try {
      res = await reauthenticateWithPassword({ password })
    } catch {
      setServerError('network')
      return
    }
    switch (res.status) {
      case 204:
        onReauthenticated()
        return
      case 400:
        if (
          hasDetailCode(res.data, ValidationErrorDetailCode.PASSWORD_MISMATCH)
        ) {
          form.setValue('password', '')
          setServerError('passwordMismatch')
          return
        }
        break
      case 401:
        // The session is already gone on the server, so the stored user is stale.
        clearUser()
        onUnauthorized()
        return
      case 409:
        if (
          hasDetailCode(
            res.data,
            PasswordNotSetErrorResponseDetailsItemCode.PASSWORD_NOT_SET,
          )
        ) {
          onPasswordNotSet()
          return
        }
        break
    }
    setServerError('network')
  }

  const clearServerError = () => setServerError(null)

  return { form, onSubmit, serverError, clearServerError }
}
