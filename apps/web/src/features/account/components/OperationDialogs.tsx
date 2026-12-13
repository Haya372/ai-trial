import type { ReauthOperation } from '../reauth'

export interface OperationDialogsProps {
  /** The operation whose dialog is open; null when none is. */
  operation: ReauthOperation | null
  onClose: () => void
  /** Called when the operation API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: (operation: ReauthOperation) => void
}

// The dialog of each operation is added by #618 to #620; until then no
// dialog opens after reauthentication.
export default function OperationDialogs(_props: OperationDialogsProps) {
  return null
}
