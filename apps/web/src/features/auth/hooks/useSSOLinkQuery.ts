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
    // A failed background refetch would replace the form, and the password
    // being typed, with an error page although the link is still valid.
    // Submitting reports an expired link anyway (SPEC-012).
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    // Reopening the page after a cancel or a link must not show the previous
    // email while refetching; the pending link is re-checked on every view.
    gcTime: 0,
  })
}
