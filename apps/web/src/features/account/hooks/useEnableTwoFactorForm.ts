import { zodResolver } from '@hookform/resolvers/zod'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  enableTwoFactorAuthentication,
  TwoFactorAlreadyEnabledErrorResponseDetailsItemCode,
  ValidationErrorDetailCode,
} from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useAuthStore } from '../../../stores/auth'

export type EnableTwoFactorServerError = 'codeMismatch' | 'expired' | 'network'

interface UseEnableTwoFactorFormCallbacks {
  onEnabled: (recoveryCodes: string[]) => void
  onAlreadyEnabled: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createEnableTwoFactorSchema(t: TFunction<'account'>) {
  return z.object({
    code: z
      .string()
      .trim()
      .regex(/^[0-9]{6}$/, t('twoFactor.enable.code.invalid')),
  })
}

type EnableTwoFactorFormValues = z.infer<
  ReturnType<typeof createEnableTwoFactorSchema>
>

export function useEnableTwoFactorForm({
  onEnabled,
  onAlreadyEnabled,
  onAccountStale,
  onUnauthorized,
}: UseEnableTwoFactorFormCallbacks) {
  const { t } = useTranslation('account')
  const clearUser = useAuthStore((s) => s.clearUser)
  // Kept outside react-hook-form's errors for the same reason as
  // useReauthPasswordForm: revalidation on a language change would replace it.
  const [serverError, setServerError] =
    useState<EnableTwoFactorServerError | null>(null)
  const schema = useMemo(() => createEnableTwoFactorSchema(t), [t])
  const form = useForm<EnableTwoFactorFormValues>({
    resolver: zodResolver(schema),
    mode: 'onSubmit',
    // The code is typed one digit at a time, so revalidating on each change
    // would flag every partial code after a failed submit.
    reValidateMode: 'onSubmit',
    defaultValues: { code: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async ({ code }: EnableTwoFactorFormValues) => {
    setServerError(null)
    let res: Awaited<ReturnType<typeof enableTwoFactorAuthentication>>
    try {
      res = await enableTwoFactorAuthentication({ code })
    } catch {
      setServerError('network')
      return
    }
    if (res.status === 401) {
      clearUser()
      onUnauthorized()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account.
    onAccountStale()
    switch (res.status) {
      case 200:
        onEnabled(res.data.recoveryCodes)
        return
      case 400:
        if (hasDetailCode(res.data, ValidationErrorDetailCode.CODE_MISMATCH)) {
          form.setValue('code', '')
          setServerError('codeMismatch')
          return
        }
        break
      case 409:
        if (
          hasDetailCode(
            res.data,
            TwoFactorAlreadyEnabledErrorResponseDetailsItemCode.TWO_FACTOR_ALREADY_ENABLED,
          )
        ) {
          onAlreadyEnabled()
          return
        }
        break
      case 410:
        setServerError('expired')
        return
    }
    setServerError('network')
  }

  const clearServerError = () => setServerError(null)

  return { form, onSubmit, serverError, clearServerError }
}
