import { useState } from 'react'
import { isReauthenticated, type ReauthOperation } from '../reauth'

interface UseReauthGateOptions {
  reauthenticatedUntil: string | undefined
  /**
   * Called when the operation may proceed: already reauthenticated on click,
   * or just reauthenticated with a password.
   */
  onProceed: (operation: ReauthOperation) => void
  now?: () => number
}

interface PendingReauth {
  operation: ReauthOperation
  expired: boolean
}

export function useReauthGate({
  reauthenticatedUntil,
  onProceed,
  now = Date.now,
}: UseReauthGateOptions) {
  const [pending, setPending] = useState<PendingReauth | null>(null)

  const request = (operation: ReauthOperation) => {
    // Checked on click rather than on render: a page left open for 10 minutes
    // would otherwise keep a stale result.
    if (isReauthenticated(reauthenticatedUntil, now())) {
      onProceed(operation)
      return
    }
    setPending({ operation, expired: false })
  }

  const handleReauthRequired = (operation: ReauthOperation) => {
    setPending({ operation, expired: true })
  }

  const onReauthenticated = () => {
    if (pending) {
      onProceed(pending.operation)
    }
    setPending(null)
  }

  const onCancel = () => setPending(null)

  return {
    request,
    handleReauthRequired,
    dialog: {
      operation: pending?.operation ?? null,
      expired: pending?.expired ?? false,
      onCancel,
      onReauthenticated,
    },
  }
}
