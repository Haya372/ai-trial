import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  changePassword,
  PasswordNotSetErrorResponseDetailsItemCode,
  ValidationErrorDetailCode,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import { newPasswordField } from '../../auth/types'
import { getPasswordResetFieldError } from '../../auth/utils'

interface ChangePasswordCallbacks {
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createChangePasswordSchema(t: TFunction<'auth'>) {
  return z.object({
    currentPassword: z.string().min(1, t('validation.passwordRequired')),
    newPassword: newPasswordField(t),
  })
}

type ChangePasswordFormValues = z.infer<
  ReturnType<typeof createChangePasswordSchema>
>

export function useChangePasswordForm({
  onClose,
  onAccountStale,
  onUnauthorized,
}: ChangePasswordCallbacks) {
  const { t } = useTranslation('account')
  const { t: tAuth } = useTranslation(['auth', 'common'])
  const clearUser = useAuthStore((s) => s.clearUser)
  // Kept outside react-hook-form's errors: useRevalidateOnLanguageChange
  // re-runs the zod schema on errored fields, which would replace the
  // mismatch with the schema's result for the current input.
  const [passwordMismatch, setPasswordMismatch] = useState(false)
  const [networkError, setNetworkError] = useState(false)
  const schema = useMemo(() => createChangePasswordSchema(tAuth), [tAuth])
  const form = useForm<ChangePasswordFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { currentPassword: '', newPassword: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (values: ChangePasswordFormValues) => {
    setPasswordMismatch(false)
    setNetworkError(false)
    let res: Awaited<ReturnType<typeof changePassword>>
    try {
      res = await changePassword(values)
    } catch {
      setNetworkError(true)
      return
    }
    if (res.status === 401) {
      // The session is already gone on the server, so the stored user is stale.
      clearUser()
      onUnauthorized()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account; a successful change also extends the
    // reauthentication.
    onAccountStale()
    switch (res.status) {
      case 204:
        toast.success(t('password.change.success'))
        onClose()
        return
      case 400: {
        if (
          hasDetailCode(res.data, ValidationErrorDetailCode.PASSWORD_MISMATCH)
        ) {
          form.setValue('currentPassword', '')
          setPasswordMismatch(true)
          return
        }
        const fieldError = getPasswordResetFieldError(
          res.data,
          tAuth,
          'newPassword',
        )
        if (fieldError) {
          form.setError('newPassword', { message: fieldError })
          return
        }
        break
      }
      case 409:
        if (
          hasDetailCode(
            res.data,
            PasswordNotSetErrorResponseDetailsItemCode.PASSWORD_NOT_SET,
          )
        ) {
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

  const clearPasswordMismatch = () => setPasswordMismatch(false)

  return {
    form,
    onSubmit,
    onInvalid,
    passwordMismatch,
    clearPasswordMismatch,
    networkError,
  }
}
