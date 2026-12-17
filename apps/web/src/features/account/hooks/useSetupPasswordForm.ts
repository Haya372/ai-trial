import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { toast } from '@repo/ui'
import { useForm } from 'react-hook-form'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  PasswordAlreadySetErrorResponseDetailsItemCode,
  setupPassword,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import { newPasswordField } from '../../auth/types'
import { getPasswordResetFieldError } from '../../auth/utils'
import { isReauthRequired } from '../reauth'

interface SetupPasswordCallbacks {
  onClose: () => void
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createSetupPasswordSchema(t: TFunction<'auth'>) {
  return z.object({ newPassword: newPasswordField(t) })
}

type SetupPasswordFormValues = z.infer<
  ReturnType<typeof createSetupPasswordSchema>
>

export function useSetupPasswordForm({
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
}: SetupPasswordCallbacks) {
  const { t } = useTranslation('account')
  const { t: tAuth } = useTranslation(['auth', 'common'])
  const clearUser = useAuthStore((s) => s.clearUser)
  const [networkError, setNetworkError] = useState(false)
  const schema = useMemo(() => createSetupPasswordSchema(tAuth), [tAuth])
  const form = useForm<SetupPasswordFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { newPassword: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (values: SetupPasswordFormValues) => {
    setNetworkError(false)
    let res: Awaited<ReturnType<typeof setupPassword>>
    try {
      res = await setupPassword(values)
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
    if (isReauthRequired(res)) {
      // The caller refetches the account as part of reopening the reauth
      // dialog.
      onReauthRequired()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account.
    onAccountStale()
    switch (res.status) {
      case 204:
        toast.success(t('password.setup.success'))
        onClose()
        return
      case 400: {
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
            PasswordAlreadySetErrorResponseDetailsItemCode.PASSWORD_ALREADY_SET,
          )
        ) {
          toast.error(t('password.setup.alreadySet'))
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

  return { form, onSubmit, onInvalid, networkError }
}
