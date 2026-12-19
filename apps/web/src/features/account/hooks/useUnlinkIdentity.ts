import { toast } from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { unlinkIdentity } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { isReauthRequired } from '../reauth'

interface UseUnlinkIdentityCallbacks {
  provider: string
  onClose: () => void
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export function useUnlinkIdentity({
  provider,
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
}: UseUnlinkIdentityCallbacks) {
  const { t } = useTranslation('account')
  const clearUser = useAuthStore((s) => s.clearUser)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [failed, setFailed] = useState(false)

  const submit = async () => {
    setFailed(false)
    setIsSubmitting(true)
    let res: Awaited<ReturnType<typeof unlinkIdentity>>
    try {
      res = await unlinkIdentity(provider)
    } catch {
      setFailed(true)
      setIsSubmitting(false)
      return
    }
    // 401 keeps isSubmitting set, so that the dialog cannot be sent again
    // before the navigation to /login completes. A success closes the dialog.
    if (res.status === 401) {
      clearUser()
      onUnauthorized()
      return
    }
    if (isReauthRequired(res)) {
      setIsSubmitting(false)
      onReauthRequired()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account.
    onAccountStale()
    if (res.status === 204) {
      toast.success(t('identity.unlink.success'))
      onClose()
      return
    }
    setFailed(true)
    setIsSubmitting(false)
  }

  return { submit, isSubmitting, failed }
}
