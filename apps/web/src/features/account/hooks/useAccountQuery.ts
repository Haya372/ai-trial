import { useQuery } from '@tanstack/react-query'
import { getAccount } from '../../../api/generated'
import { accountKeys } from '../../../lib/queryKeys'
import { useAuthStore } from '../../../stores/auth'

export class AccountUnauthorizedError extends Error {}

export function useAccountQuery() {
  const clearUser = useAuthStore((s) => s.clearUser)

  return useQuery({
    queryKey: accountKeys.detail,
    queryFn: async () => {
      const res = await getAccount()
      if (res.status === 200) {
        return res.data
      }
      if (res.status === 401) {
        // The session is already gone on the server, so the stored user is stale.
        clearUser()
        throw new AccountUnauthorizedError()
      }
      throw new Error(`unexpected status ${res.status}`)
    },
    // Instead of retrying automatically, the failure state offers a reload
    // button (SPEC-014); retries would also keep the loading state and delay
    // the redirect on 401.
    retry: false,
    // Reopening the page must fetch again instead of showing the previous
    // result, which would hide a failed fetch (SPEC-014) or show the account
    // of a user who was logged in before in the same tab.
    gcTime: 0,
  })
}
