import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useUnlinkIdentity } from '../hooks/useUnlinkIdentity'
import ConfirmOperationContent from './ConfirmOperationContent'
import { PasswordDialog } from './PasswordFormParts'

interface UnlinkIdentityDialogProps {
  open: boolean
  provider: string
  onClose: () => void
  /** Called when the API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function UnlinkIdentityDialog({
  open,
  ...formProps
}: UnlinkIdentityDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('identity.unlink.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      <UnlinkIdentityForm {...formProps} onBusyChange={setBusy} />
    </PasswordDialog>
  )
}

function UnlinkIdentityForm({
  onBusyChange,
  ...callbacks
}: Omit<UnlinkIdentityDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const { submit, isSubmitting, failed } = useUnlinkIdentity(callbacks)

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <ConfirmOperationContent
      description={t('identity.unlink.description')}
      confirmLabel={t('identity.unlink.submit')}
      confirmVariant="primary"
      cancelLabel={t('identity.unlink.cancel')}
      errorMessage={failed ? t('identity.unlink.network') : null}
      busy={isSubmitting}
      onConfirm={() => void submit()}
      onClose={callbacks.onClose}
    />
  )
}
