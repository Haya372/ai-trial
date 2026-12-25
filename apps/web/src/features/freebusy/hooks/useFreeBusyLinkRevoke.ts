import { toast } from '@repo/ui'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  deleteFreeBusyLink,
  type FreeBusyLinkSummary,
} from '../../../api/generated'
import { freeBusyLinksKeys } from '../../../lib/queryKeys'
import { useAuthStore } from '../../../stores/auth'

export function useFreeBusyLinkRevoke({
  onUnauthorized,
}: {
  onUnauthorized: () => void
}) {
  const { t } = useTranslation('freebusy')
  const queryClient = useQueryClient()
  const clearUser = useAuthStore((s) => s.clearUser)
  const [target, setTarget] = useState<FreeBusyLinkSummary | null>(null)
  const [isRevoking, setIsRevoking] = useState(false)
  const [hasError, setHasError] = useState(false)

  const requestRevoke = (link: FreeBusyLinkSummary) => {
    setHasError(false)
    setTarget(link)
  }

  const cancelRevoke = () => {
    setHasError(false)
    setTarget(null)
  }

  const confirmRevoke = async () => {
    if (!target) return
    setHasError(false)
    setIsRevoking(true)
    try {
      const res = await deleteFreeBusyLink(target.id)
      // 404 means another tab or device already revoked it, so the link is
      // gone either way (SPEC-015).
      if (res.status === 204 || res.status === 404) {
        // Removed from the cache instead of refetched: links that expired
        // after the page loaded stay listed until a reload (SPEC-015).
        // A fetch that started before the delete would put the row back.
        await queryClient.cancelQueries({ queryKey: freeBusyLinksKeys.list })
        queryClient.setQueryData<FreeBusyLinkSummary[]>(
          freeBusyLinksKeys.list,
          (links) => links?.filter((link) => link.id !== target.id),
        )
        toast.success(t('revoke.success'))
        setTarget(null)
        return
      }
      if (res.status === 401) {
        clearUser()
        onUnauthorized()
        return
      }
      setHasError(true)
    } catch {
      setHasError(true)
    } finally {
      setIsRevoking(false)
    }
  }

  return {
    target,
    requestRevoke,
    cancelRevoke,
    confirmRevoke,
    isRevoking,
    hasError,
  }
}
