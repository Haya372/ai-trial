import { useState } from 'react'
import { cancelSSOLink } from '../../../api/generated'

export function useSSOLinkCancel(onCancelled: () => void) {
  const [isCancelling, setIsCancelling] = useState(false)

  const cancel = async () => {
    setIsCancelling(true)
    try {
      await cancelSSOLink()
    } catch {
      // The user chose to leave; the server also expires the cookie on its
      // own errors, so a failed delete must not keep them on this page.
    }
    onCancelled()
  }

  return { cancel, isCancelling }
}
