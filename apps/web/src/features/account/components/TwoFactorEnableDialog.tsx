import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Text,
  toast,
} from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useTwoFactorRegistration } from '../hooks/useTwoFactorRegistration'
import RecoveryCodesContent from './RecoveryCodesContent'
import TwoFactorRegistrationForm from './TwoFactorRegistrationForm'

interface TwoFactorEnableDialogProps {
  open: boolean
  onClose: () => void
  /** Called when starting the registration returns 403 REAUTH_REQUIRED. */
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function TwoFactorEnableDialog({
  open,
  ...contentProps
}: TwoFactorEnableDialogProps) {
  const [busy, setBusy] = useState(false)
  const [showingRecoveryCodes, setShowingRecoveryCodes] = useState(false)

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        // Escape and outside clicks still request a close. Ignore them while
        // sending (the request could still succeed), and while the recovery
        // codes are shown, so that they are not dismissed before being saved
        // (SPEC-016).
        if (!next && !busy && !showingRecoveryCodes) contentProps.onClose()
      }}
    >
      <DialogContent>
        {/* Mounted only while open, so that closing drops the secret, the
            input and the recovery codes, and reopening starts a new
            registration. */}
        {open && (
          <TwoFactorEnableContent
            {...contentProps}
            onBusyChange={setBusy}
            onShowingRecoveryCodesChange={setShowingRecoveryCodes}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function TwoFactorEnableContent({
  onClose,
  onReauthRequired,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
  onShowingRecoveryCodesChange,
}: Omit<TwoFactorEnableDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
  onShowingRecoveryCodesChange: (showing: boolean) => void
}) {
  const { t } = useTranslation('account')
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null)

  useBusyReport(recoveryCodes !== null, onShowingRecoveryCodesChange)

  const handleAlreadyEnabled = () => {
    toast.error(t('twoFactor.enable.alreadyEnabled'))
    onAccountStale()
    onClose()
  }

  const { state, start } = useTwoFactorRegistration({
    onReauthRequired,
    onAlreadyEnabled: handleAlreadyEnabled,
    onPasswordRequired: () => {
      onAccountStale()
      onClose()
    },
    onUnauthorized,
  })

  if (recoveryCodes !== null) {
    return (
      <>
        <DialogHeader>
          <DialogTitle>{t('twoFactor.recoveryCodes.title')}</DialogTitle>
        </DialogHeader>
        <RecoveryCodesContent recoveryCodes={recoveryCodes} onClose={onClose} />
      </>
    )
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('twoFactor.enable.title')}</DialogTitle>
      </DialogHeader>
      {state.status === 'ready' ? (
        <TwoFactorRegistrationForm
          secret={state.secret}
          otpauthUri={state.otpauthUri}
          onEnabled={(codes) => {
            setRecoveryCodes(codes)
            onAccountStale()
          }}
          onAlreadyEnabled={handleAlreadyEnabled}
          onRestart={() => void start()}
          onCancel={onClose}
          onUnauthorized={onUnauthorized}
          onBusyChange={onBusyChange}
        />
      ) : (
        <div className="flex flex-col gap-4">
          {state.status === 'starting' ? (
            <Text>{t('twoFactor.enable.preparing')}</Text>
          ) : (
            <Alert variant="destructive">
              <AlertDescription>
                {t('twoFactor.enable.startFailed')}
              </AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('twoFactor.enable.cancel')}
            </Button>
            {state.status === 'failed' && (
              <Button
                type="button"
                variant="primary"
                onClick={() => void start()}
              >
                {t('twoFactor.enable.retry')}
              </Button>
            )}
          </DialogFooter>
        </div>
      )}
    </>
  )
}
