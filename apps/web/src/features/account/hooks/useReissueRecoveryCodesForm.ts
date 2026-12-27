import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  reissueRecoveryCodes,
  TwoFactorNotEnabledErrorResponseDetailsItemCode,
  ValidationErrorDetailCode,
} from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useAuthStore } from '../../../stores/auth'

interface UseReissueRecoveryCodesFormOptions {
  onReissued: (recoveryCodes: string[]) => void
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createReissueRecoveryCodesSchema(t: TFunction<'auth'>) {
  return z.object({
    // Not trimmed: spaces are part of the password.
    password: z.string().min(1, t('validation.passwordRequired')),
    // Recovery codes are not accepted here (SPEC-016).
    code: z
      .string()
      .trim()
      .min(1, t('validation.codeRequired'))
      .regex(/^[0-9]{6}$/, t('validation.codeInvalid')),
  })
}

type ReissueRecoveryCodesFormValues = z.infer<
  ReturnType<typeof createReissueRecoveryCodesSchema>
>

export function useReissueRecoveryCodesForm({
  onReissued,
  onClose,
  onAccountStale,
  onUnauthorized,
}: UseReissueRecoveryCodesFormOptions) {
  const { t } = useTranslation('account')
  const { t: tAuth } = useTranslation(['auth', 'common'])
  const clearUser = useAuthStore((s) => s.clearUser)
  // Kept outside react-hook-form's errors for the same reason as
  // useChangePasswordForm: revalidation on a language change would replace
  // the mismatch.
  const [mismatch, setMismatch] = useState(false)
  const [networkError, setNetworkError] = useState(false)
  const schema = useMemo(() => createReissueRecoveryCodesSchema(tAuth), [tAuth])
  const form = useForm<ReissueRecoveryCodesFormValues>({
    resolver: zodResolver(schema),
    mode: 'onSubmit',
    // The code is typed one digit at a time, so revalidating on each change
    // would flag every partial code after a failed submit.
    reValidateMode: 'onSubmit',
    defaultValues: { password: '', code: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (values: ReissueRecoveryCodesFormValues) => {
    setMismatch(false)
    setNetworkError(false)
    let res: Awaited<ReturnType<typeof reissueRecoveryCodes>>
    try {
      res = await reissueRecoveryCodes(values)
    } catch {
      setNetworkError(true)
      return
    }
    if (res.status === 401) {
      clearUser()
      onUnauthorized()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account; a reissue also resets the remaining count.
    onAccountStale()
    switch (res.status) {
      case 200:
        onReissued(res.data.recoveryCodes)
        return
      case 400:
        if (
          hasDetailCode(
            res.data,
            ValidationErrorDetailCode.PASSWORD_OR_CODE_MISMATCH,
          )
        ) {
          form.setValue('password', '')
          form.setValue('code', '')
          setMismatch(true)
          return
        }
        break
      case 409:
        if (
          hasDetailCode(
            res.data,
            TwoFactorNotEnabledErrorResponseDetailsItemCode.TWO_FACTOR_NOT_ENABLED,
          )
        ) {
          toast.error(t('twoFactor.notEnabled'))
          onClose()
          return
        }
        break
    }
    setNetworkError(true)
  }

  // A submit stopped by the client-side checks must not leave the previous
  // network error next to the new input errors.
  const onInvalid = () => setNetworkError(false)

  const clearMismatch = () => setMismatch(false)

  return { form, onSubmit, onInvalid, mismatch, clearMismatch, networkError }
}
