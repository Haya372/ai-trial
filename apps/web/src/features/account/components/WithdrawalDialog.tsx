import { Alert, AlertDescription, Button, DialogFooter, Text } from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useWithdrawAccount } from '../hooks/useWithdrawAccount'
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
    <div className="flex flex-col gap-4">
      <Text>{t('withdrawal.confirm.description')}</Text>
      {failed && (
        <Alert variant="destructive">
          <AlertDescription>{t('withdrawal.confirm.failed')}</AlertDescription>
        </Alert>
      )}
      <DialogFooter>
        <Button
          type="button"
          variant="outline"
          onClick={callbacks.onClose}
          disabled={isSubmitting}
        >
          {t('withdrawal.confirm.cancel')}
        </Button>
        <Button
          type="button"
          variant="destructive"
          onClick={() => void submit()}
          loading={isSubmitting}
        >
          {t('withdrawal.confirm.submit')}
        </Button>
      </DialogFooter>
    </div>
  )
}
