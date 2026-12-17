import type { ReauthOperation } from '../reauth'
import PasswordSetupDialog from './PasswordSetupDialog'

export interface OperationDialogsProps {
  operation: ReauthOperation | null
  onClose: () => void
  /** Called when the operation API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: (operation: ReauthOperation) => void
  /** Called after an operation response, since the account may have changed. */
  onAccountStale: () => void
  onUnauthorized: () => void
}

// #619 and #620 add the dialogs of the other operations.
export default function OperationDialogs({
  operation,
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
}: OperationDialogsProps) {
  return (
    <PasswordSetupDialog
      open={operation === 'passwordSetup'}
      onClose={onClose}
      onReauthRequired={() => onReauthRequired('passwordSetup')}
      onAccountStale={onAccountStale}
      onUnauthorized={onUnauthorized}
    />
  )
}
