import { useQuery } from '@tanstack/react-query'
import { searchEvents } from '../../../api/generated'
import { eventsKeys } from '../../../lib/queryKeys'

export function useEventSearchQuery(q: string, todayStartAt: string) {
  return useQuery({
    queryKey: eventsKeys.search(q, todayStartAt),
    queryFn: async () => {
      const res = await searchEvents({ q, todayStartAt })
      if (res.status !== 200) {
        throw res
      }
      return res.data
    },
  })
}
