import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  type AccountResponseSessionIssuedVia,
  disableTwoFactorAuthentication,
  TwoFactorNotEnabledErrorResponseDetailsItemCode,
  ValidationErrorDetailCode,
} from '../../../api/generated'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useAuthStore } from '../../../stores/auth'

interface UseDisableTwoFactorFormOptions {
  sessionIssuedVia: AccountResponseSessionIssuedVia
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createDisableTwoFactorSchema(
  t: TFunction<'auth'>,
  requiresCode: boolean,
) {
  return z.object({
    // Not trimmed: spaces are part of the password.
    password: z.string().min(1, t('validation.passwordRequired')),
    // Any non-empty value is sent: values other than six digits are checked
    // as recovery codes by the server (SPEC-016).
    code: requiresCode
      ? z.string().trim().min(1, t('validation.codeRequired'))
      : z.string(),
  })
}

type DisableTwoFactorFormValues = z.infer<
  ReturnType<typeof createDisableTwoFactorSchema>
>

export function useDisableTwoFactorForm({
  sessionIssuedVia,
  onClose,
  onAccountStale,
  onUnauthorized,
}: UseDisableTwoFactorFormOptions) {
  const { t } = useTranslation('account')
  const { t: tAuth } = useTranslation(['auth', 'common'])
  const clearUser = useAuthStore((s) => s.clearUser)
  // A session issued by SSO already proved the IdP, so only the password is
  // asked (SPEC-016). The server makes the same decision on its own.
  const requiresCode = sessionIssuedVia !== 'sso'
  // Kept outside react-hook-form's errors for the same reason as
  // useChangePasswordForm: revalidation on a language change would replace
  // the mismatch.
  const [mismatch, setMismatch] = useState(false)
  const [networkError, setNetworkError] = useState(false)
  const schema = useMemo(
    () => createDisableTwoFactorSchema(tAuth, requiresCode),
    [tAuth, requiresCode],
  )
  const form = useForm<DisableTwoFactorFormValues>({
    resolver: zodResolver(schema),
    mode: 'onSubmit',
    reValidateMode: 'onSubmit',
    defaultValues: { password: '', code: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async ({ password, code }: DisableTwoFactorFormValues) => {
    setMismatch(false)
    setNetworkError(false)
    let res: Awaited<ReturnType<typeof disableTwoFactorAuthentication>>
    try {
      res = await disableTwoFactorAuthentication(
        requiresCode ? { password, code } : { password },
      )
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
    // changed the account.
    onAccountStale()
    switch (res.status) {
      case 204:
        toast.success(t('twoFactor.disable.success'))
        onClose()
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

  return {
    form,
    onSubmit,
    onInvalid,
    requiresCode,
    mismatch,
    clearMismatch,
    networkError,
  }
}
