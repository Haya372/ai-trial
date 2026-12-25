import { useQuery } from '@tanstack/react-query'
import { listFreeBusyLinks } from '../../../api/generated'
import { freeBusyLinksKeys } from '../../../lib/queryKeys'
import { useAuthStore } from '../../../stores/auth'

export class FreeBusyLinksUnauthorizedError extends Error {}

export function useFreeBusyLinksQuery() {
  const clearUser = useAuthStore((s) => s.clearUser)

  return useQuery({
    queryKey: freeBusyLinksKeys.list,
    queryFn: async () => {
      const res = await listFreeBusyLinks()
      if (res.status === 200) {
        return res.data.links
      }
      if (res.status === 401) {
        // The session is already gone on the server, so the stored user is stale.
        clearUser()
        throw new FreeBusyLinksUnauthorizedError()
      }
      throw new Error(`unexpected status ${res.status}`)
    },
    // The failure state offers a reload button instead (SPEC-015), and
    // retries would delay the redirect on 401.
    retry: false,
    // Reopening the page must fetch again (SPEC-015) instead of showing the
    // list of a previous visit or of a user who was logged in before.
    gcTime: 0,
    // Links that expire after the list is shown stay listed until a reload
    // (SPEC-015); a refetch on focus or reconnect would drop them.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}
