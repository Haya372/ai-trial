import { useEffect } from 'react'

// The busy flag lives in the dialog body's hook, while the Dialog that must
// ignore close requests is the parent. Reporting the flag itself, rather than
// wrapping the submit handler, also follows isRedirecting turning false on a
// bfcache restore.
export function useBusyReport(
  busy: boolean,
  onBusyChange: (busy: boolean) => void,
) {
  useEffect(() => {
    onBusyChange(busy)
    return () => onBusyChange(false)
  }, [busy, onBusyChange])
}
