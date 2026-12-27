import { Button, DialogFooter, Form, Text } from '@repo/ui'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { AccountResponseSessionIssuedVia } from '../../../api/generated'
import { useBusyReport } from '../hooks/useBusyReport'
import { useDisableTwoFactorForm } from '../hooks/useDisableTwoFactorForm'
import { NetworkErrorAlert, PasswordDialog } from './PasswordFormParts'
import TwoFactorCredentialField from './TwoFactorCredentialField'

interface TwoFactorDisableDialogProps {
  open: boolean
  sessionIssuedVia: AccountResponseSessionIssuedVia
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function TwoFactorDisableDialog({
  open,
  ...formProps
}: TwoFactorDisableDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('twoFactor.disable.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      {/* Same as RecoveryCodesReissueDialog: Base UI keeps the popup mounted
          until the exit animation ends, so unmount the form as soon as it
          closes for a reopen to start from an empty form. */}
      {open && <TwoFactorDisableForm {...formProps} onBusyChange={setBusy} />}
    </PasswordDialog>
  )
}

function TwoFactorDisableForm({
  sessionIssuedVia,
  onClose,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
}: Omit<TwoFactorDisableDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const {
    form,
    onSubmit,
    onInvalid,
    requiresCode,
    mismatch,
    clearMismatch,
    networkError,
  } = useDisableTwoFactorForm({
    sessionIssuedVia,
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
        <Text>{t('twoFactor.disable.description')}</Text>
        {!requiresCode && <Text>{t('twoFactor.disable.ssoNote')}</Text>}
        <TwoFactorCredentialField
          control={form.control}
          name="password"
          label={t('twoFactor.disable.password')}
          type="password"
          autoComplete="current-password"
          mismatch={mismatch}
          mismatchId={mismatchId}
          mismatchMessage={
            requiresCode ? undefined : t('twoFactor.disable.errors.ssoMismatch')
          }
          onEdit={clearMismatch}
        />
        {requiresCode && (
          <TwoFactorCredentialField
            control={form.control}
            name="code"
            label={t('twoFactor.disable.code')}
            type="text"
            autoComplete="one-time-code"
            mismatch={mismatch}
            mismatchId={mismatchId}
            mismatchMessage={t('twoFactor.disable.errors.mismatch')}
            onEdit={clearMismatch}
          />
        )}
        {networkError && <NetworkErrorAlert />}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={isSubmitting}
          >
            {t('twoFactor.disable.cancel')}
          </Button>
          <Button type="submit" variant="destructive" loading={isSubmitting}>
            {t('twoFactor.disable.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
