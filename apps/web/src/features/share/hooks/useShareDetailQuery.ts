import { useQuery } from '@tanstack/react-query'
import { getShareByToken } from '../../../api/generated'
import { sharesKeys } from '../../../lib/queryKeys'
import { toShareDetailError } from '../utils'
import type { ShareDetailError } from '../utils'

export function useShareDetailQuery(token: string) {
  return useQuery({
    queryKey: sharesKeys.detail(token),
    queryFn: async () => {
      // The router decodes the path param and the generated client puts it
      // into the URL as is, so a token with / ? # would fetch another API.
      const res = await getShareByToken(encodeURIComponent(token))
      if (res.status === 200) {
        return res.data
      }
      throw toShareDetailError(res.status, res.data)
    },
    retry: false,
    staleTime: 0,
  })
}

export type { ShareDetailError }
