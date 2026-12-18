import { Alert, AlertDescription, Button, DialogFooter, Text } from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useUnlinkIdentity } from '../hooks/useUnlinkIdentity'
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
    <div className="flex flex-col gap-4">
      <Text>{t('identity.unlink.description')}</Text>
      {failed && (
        <Alert variant="destructive">
          <AlertDescription>{t('identity.unlink.network')}</AlertDescription>
        </Alert>
      )}
      <DialogFooter>
        <Button
          type="button"
          variant="outline"
          onClick={callbacks.onClose}
          disabled={isSubmitting}
        >
          {t('identity.unlink.cancel')}
        </Button>
        <Button
          type="button"
          variant="primary"
          onClick={() => void submit()}
          loading={isSubmitting}
        >
          {t('identity.unlink.submit')}
        </Button>
      </DialogFooter>
    </div>
  )
}
