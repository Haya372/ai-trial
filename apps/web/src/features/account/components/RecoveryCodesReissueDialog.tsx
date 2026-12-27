import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Form,
  Text,
} from '@repo/ui'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useReissueRecoveryCodesForm } from '../hooks/useReissueRecoveryCodesForm'
import { NetworkErrorAlert } from './PasswordFormParts'
import RecoveryCodesContent from './RecoveryCodesContent'
import TwoFactorCredentialField from './TwoFactorCredentialField'

interface RecoveryCodesReissueDialogProps {
  open: boolean
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function RecoveryCodesReissueDialog({
  open,
  ...contentProps
}: RecoveryCodesReissueDialogProps) {
  const [busy, setBusy] = useState(false)
  const [showingRecoveryCodes, setShowingRecoveryCodes] = useState(false)

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        // Same as TwoFactorEnableDialog: ignore Escape and outside clicks
        // while sending (the request could still succeed) and while the
        // recovery codes are shown, so that they are not dismissed before
        // being saved (SPEC-016).
        if (!next && !busy && !showingRecoveryCodes) contentProps.onClose()
      }}
    >
      <DialogContent>
        {/* Base UI keeps the popup mounted until the exit animation ends.
            Unmount the content as soon as it closes, so that the recovery
            codes do not stay visible while it fades out and a reopen starts
            from an empty form. */}
        {open && (
          <RecoveryCodesReissueContent
            {...contentProps}
            onBusyChange={setBusy}
            onShowingRecoveryCodesChange={setShowingRecoveryCodes}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function RecoveryCodesReissueContent({
  onClose,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
  onShowingRecoveryCodesChange,
}: Omit<RecoveryCodesReissueDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
  onShowingRecoveryCodesChange: (showing: boolean) => void
}) {
  const { t } = useTranslation('account')
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null)

  useBusyReport(recoveryCodes !== null, onShowingRecoveryCodesChange)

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
        <DialogTitle>{t('twoFactor.reissue.title')}</DialogTitle>
      </DialogHeader>
      <RecoveryCodesReissueForm
        onReissued={setRecoveryCodes}
        onClose={onClose}
        onAccountStale={onAccountStale}
        onUnauthorized={onUnauthorized}
        onBusyChange={onBusyChange}
      />
    </>
  )
}

function RecoveryCodesReissueForm({
  onReissued,
  onClose,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
}: Omit<RecoveryCodesReissueDialogProps, 'open'> & {
  onReissued: (recoveryCodes: string[]) => void
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const { form, onSubmit, onInvalid, mismatch, clearMismatch, networkError } =
    useReissueRecoveryCodesForm({
      onReissued,
      onClose,
      onAccountStale,
      onUnauthorized,
    })
  const isSubmitting = form.formState.isSubmitting
  const mismatchId = useId()

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit, onInvalid)}
        className="flex flex-col gap-4"
      >
        <Text>{t('twoFactor.reissue.description')}</Text>
        <TwoFactorCredentialField
          control={form.control}
          name="password"
          label={t('twoFactor.reissue.password')}
          type="password"
          autoComplete="current-password"
          mismatch={mismatch}
          mismatchId={mismatchId}
          onEdit={clearMismatch}
        />
        <TwoFactorCredentialField
          control={form.control}
          name="code"
          label={t('twoFactor.reissue.code')}
          type="text"
          autoComplete="one-time-code"
          inputMode="numeric"
          mismatch={mismatch}
          mismatchId={mismatchId}
          mismatchMessage={t('twoFactor.reissue.errors.mismatch')}
          onEdit={clearMismatch}
        />
        {networkError && <NetworkErrorAlert />}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={isSubmitting}
          >
            {t('twoFactor.reissue.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('twoFactor.reissue.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
