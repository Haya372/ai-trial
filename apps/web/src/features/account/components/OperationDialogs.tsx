import type { ReauthOperation } from '../reauth'

export interface OperationDialogsProps {
  operation: ReauthOperation | null
  onClose: () => void
  /** Called when the operation API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: (operation: ReauthOperation) => void
}

// #618 to #620 add the dialog of each operation; until then no operation
// dialog opens.
export default function OperationDialogs(_props: OperationDialogsProps) {
  return null
}
