import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useWithdrawAccount } from '../hooks/useWithdrawAccount'
import ConfirmOperationContent from './ConfirmOperationContent'
import { PasswordDialog } from './PasswordFormParts'

interface WithdrawalDialogProps {
  open: boolean
  onClose: () => void
  /** Called when the API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
  onWithdrawn: () => void
}

export default function WithdrawalDialog({
  open,
  ...formProps
}: WithdrawalDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('withdrawal.confirm.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      <WithdrawalForm {...formProps} onBusyChange={setBusy} />
    </PasswordDialog>
  )
}

function WithdrawalForm({
  onBusyChange,
  ...callbacks
}: Omit<WithdrawalDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const { submit, isSubmitting, failed } = useWithdrawAccount(callbacks)

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <ConfirmOperationContent
      description={t('withdrawal.confirm.description')}
      confirmLabel={t('withdrawal.confirm.submit')}
      confirmVariant="destructive"
      cancelLabel={t('withdrawal.confirm.cancel')}
      errorMessage={failed ? t('withdrawal.confirm.failed') : null}
      busy={isSubmitting}
      onConfirm={() => void submit()}
      onClose={callbacks.onClose}
    />
  )
}
