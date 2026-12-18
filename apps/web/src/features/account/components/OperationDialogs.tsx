import type { ReauthOperation } from '../reauth'
import EmailChangeDialog from './EmailChangeDialog'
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

// #620 adds the dialogs of the remaining operations.
export default function OperationDialogs({
  operation,
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
}: OperationDialogsProps) {
  return (
    <>
      <PasswordSetupDialog
        open={operation === 'passwordSetup'}
        onClose={onClose}
        onReauthRequired={() => onReauthRequired('passwordSetup')}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <EmailChangeDialog
        open={operation === 'emailChange'}
        onClose={onClose}
        onReauthRequired={() => onReauthRequired('emailChange')}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
    </>
  )
}
