import { useQuery } from '@tanstack/react-query'
import { getCurrentSSOLink } from '../../../api/generated'
import { ssoKeys } from '../../../lib/queryKeys'

export class SSOLinkExpiredError extends Error {}

export function useSSOLinkQuery() {
  return useQuery({
    queryKey: ssoKeys.currentLink,
    queryFn: async () => {
      const res = await getCurrentSSOLink()
      if (res.status === 200) {
        return res.data
      }
      if (res.status === 410) {
        throw new SSOLinkExpiredError()
      }
      throw new Error(`unexpected status ${res.status}`)
    },
    retry: false,
    // Reopening the page after a cancel or a link must not show the previous
    // email while refetching; the pending link is re-checked on every view.
    gcTime: 0,
  })
}
