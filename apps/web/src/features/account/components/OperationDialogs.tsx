import type { ReauthOperation } from '../reauth'
import EmailChangeDialog from './EmailChangeDialog'
import PasswordSetupDialog from './PasswordSetupDialog'
import TwoFactorEnableDialog from './TwoFactorEnableDialog'
import UnlinkIdentityDialog from './UnlinkIdentityDialog'
import WithdrawalDialog from './WithdrawalDialog'

export interface OperationDialogsProps {
  operation: ReauthOperation | null
  unlinkProvider: string | null
  onClose: () => void
  /** Called when the operation API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: (operation: ReauthOperation) => void
  /** Called after an operation response, since the account may have changed. */
  onAccountStale: () => void
  onUnauthorized: () => void
  onWithdrawn: () => void
}

export default function OperationDialogs({
  operation,
  unlinkProvider,
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
  onWithdrawn,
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
      <UnlinkIdentityDialog
        open={operation === 'unlinkIdentity' && unlinkProvider !== null}
        provider={unlinkProvider ?? ''}
        onClose={onClose}
        onReauthRequired={() => onReauthRequired('unlinkIdentity')}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
      <WithdrawalDialog
        open={operation === 'withdrawal'}
        onClose={onClose}
        onReauthRequired={() => onReauthRequired('withdrawal')}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
        onWithdrawn={onWithdrawn}
      />
      <TwoFactorEnableDialog
        open={operation === 'twoFactorEnable'}
        onClose={onClose}
        onReauthRequired={() => onReauthRequired('twoFactorEnable')}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
      />
    </>
  )
}
