import { useQueryClient } from '@tanstack/react-query'
import { toast } from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { withdrawAccount } from '../../../api/generated'
import { useAuthStore } from '../../../stores/auth'
import { isReauthRequired } from '../reauth'

interface UseWithdrawAccountCallbacks {
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
  onWithdrawn: () => void
}

export function useWithdrawAccount({
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
  onWithdrawn,
}: UseWithdrawAccountCallbacks) {
  const { t } = useTranslation('account')
  const clearUser = useAuthStore((s) => s.clearUser)
  const queryClient = useQueryClient()
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [failed, setFailed] = useState(false)

  const submit = async () => {
    setFailed(false)
    setIsSubmitting(true)
    let res: Awaited<ReturnType<typeof withdrawAccount>>
    try {
      res = await withdrawAccount()
    } catch {
      setFailed(true)
      setIsSubmitting(false)
      return
    }
    // 401 and the success that navigates to /login keep isSubmitting set, so
    // that the dialog cannot be sent again before the navigation completes.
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
    if (res.status === 204) {
      clearUser()
      queryClient.clear()
      toast.success(t('withdrawal.confirm.success'))
      onWithdrawn()
      return
    }
    // The account was not deleted; refetch to get the current state.
    onAccountStale()
    setFailed(true)
    setIsSubmitting(false)
  }

  return { submit, isSubmitting, failed }
}
