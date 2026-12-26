import { useQuery } from '@tanstack/react-query'
import type { FreeBusyViewResponse } from '../../../api/generated'
import { getFreeBusy } from '../../../api/generated'
import { freeBusyViewKeys } from '../../../lib/queryKeys'
import { useAuthStore } from '../../../stores/auth'

export type FreeBusyViewError =
  | { kind: 'unauthorized' }
  // 404 and 410 show the same page (SPEC-015).
  | { kind: 'invalid' }
  | { kind: 'unknown' }

export function useFreeBusyViewQuery(token: string) {
  const clearUser = useAuthStore((s) => s.clearUser)

  return useQuery<FreeBusyViewResponse, FreeBusyViewError>({
    queryKey: freeBusyViewKeys.detail(token),
    queryFn: async () => {
      let res: Awaited<ReturnType<typeof getFreeBusy>>
      try {
        // The router decodes the path param and the generated client puts it
        // into the URL as is, so a token with / ? # would fetch another API.
        res = await getFreeBusy(encodeURIComponent(token))
      } catch {
        throw { kind: 'unknown' } satisfies FreeBusyViewError
      }
      if (res.status === 200) {
        return res.data
      }
      if (res.status === 401) {
        // The session is already gone on the server, so the stored user is stale.
        clearUser()
        throw { kind: 'unauthorized' } satisfies FreeBusyViewError
      }
      if (res.status === 404 || res.status === 410) {
        throw { kind: 'invalid' } satisfies FreeBusyViewError
      }
      throw { kind: 'unknown' } satisfies FreeBusyViewError
    },
    // The failure state offers a reload button instead (SPEC-015), and
    // retries would delay the redirect on 401.
    retry: false,
    // Reopening the page must judge the publisher's events again (SPEC-015)
    // instead of showing the result of a previous visit.
    gcTime: 0,
    // What is shown stays until a reload even after the link expires or the
    // publisher's events change (SPEC-015).
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}
