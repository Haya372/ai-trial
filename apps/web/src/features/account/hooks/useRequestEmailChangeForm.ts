import { zodResolver } from '@hookform/resolvers/zod'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  ValidationErrorDetailCode,
  requestEmailChange,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useRevalidateOnLanguageChange } from '../../../hooks/useRevalidateOnLanguageChange'
import { useAuthStore } from '../../../stores/auth'
import { isReauthRequired } from '../reauth'

interface RequestEmailChangeCallbacks {
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

function createEmailChangeSchema(t: TFunction<'auth'>) {
  return z.object({
    newEmail: z
      .string()
      .trim()
      .min(1, t('validation.emailRequired'))
      .email(t('validation.emailInvalid')),
  })
}

type EmailChangeFormValues = z.infer<ReturnType<typeof createEmailChangeSchema>>

export function useRequestEmailChangeForm({
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
}: RequestEmailChangeCallbacks) {
  const { t: tAuth } = useTranslation('auth')
  const { t } = useTranslation('account')
  const clearUser = useAuthStore((s) => s.clearUser)
  const [sentTo, setSentTo] = useState<string | null>(null)
  const schema = useMemo(() => createEmailChangeSchema(tAuth), [tAuth])
  const form = useForm<EmailChangeFormValues>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { newEmail: '' },
  })

  useRevalidateOnLanguageChange(form)

  const onSubmit = async (values: EmailChangeFormValues) => {
    const trimmedEmail = values.newEmail.trim()
    let res: Awaited<ReturnType<typeof requestEmailChange>>
    try {
      res = await requestEmailChange({ newEmail: trimmedEmail })
    } catch {
      form.setError('newEmail', {
        message: t('email.change.errors.network'),
      })
      return
    }

    if (res.status === 401) {
      // The session is already gone on the server, so the stored user is stale.
      clearUser()
      onUnauthorized()
      return
    }
    if (isReauthRequired(res)) {
      // The caller refetches the account as part of reopening the reauth dialog.
      onReauthRequired()
      return
    }

    // SPEC-014: refetch after every response, since another tab may have
    // changed the account.
    onAccountStale()

    switch (res.status) {
      case 202:
        setSentTo(trimmedEmail)
        return
      case 400:
        if (
          hasDetailCode(res.data, ValidationErrorDetailCode.SAME_AS_CURRENT)
        ) {
          form.setError('newEmail', {
            message: t('email.change.errors.sameAsCurrent'),
          })
          return
        }
        form.setError('newEmail', {
          message: tAuth('validation.emailInvalid'),
        })
        return
      case 429:
        form.setError('newEmail', {
          message: t('email.change.errors.tooManyRequests'),
        })
        return
    }

    form.setError('newEmail', {
      message: t('email.change.errors.network'),
    })
  }

  return { form, onSubmit, sentTo }
}
