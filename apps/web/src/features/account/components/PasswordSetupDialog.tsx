import { Button, DialogFooter, Form } from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useSetupPasswordForm } from '../hooks/useSetupPasswordForm'
import {
  NetworkErrorAlert,
  NewPasswordFormField,
  PasswordDialog,
} from './PasswordFormParts'

interface PasswordSetupDialogProps {
  open: boolean
  onClose: () => void
  /** Called when the API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function PasswordSetupDialog({
  open,
  ...formProps
}: PasswordSetupDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('password.setup.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      <PasswordSetupForm {...formProps} onBusyChange={setBusy} />
    </PasswordDialog>
  )
}

function PasswordSetupForm({
  onBusyChange,
  ...callbacks
}: Omit<PasswordSetupDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const { form, onSubmit, onInvalid, networkError } =
    useSetupPasswordForm(callbacks)
  const isSubmitting = form.formState.isSubmitting

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit, onInvalid)}
        className="flex flex-col gap-4"
      >
        <NewPasswordFormField
          control={form.control}
          name="newPassword"
          label={t('password.setup.newPassword')}
        />
        {networkError && <NetworkErrorAlert />}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={callbacks.onClose}
            disabled={isSubmitting}
          >
            {t('password.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('password.setup.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
