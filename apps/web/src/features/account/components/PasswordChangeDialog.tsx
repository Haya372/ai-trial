import {
  Button,
  DialogFooter,
  Form,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
} from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useChangePasswordForm } from '../hooks/useChangePasswordForm'
import {
  NetworkErrorAlert,
  NewPasswordFormField,
  PasswordDialog,
} from './PasswordFormParts'

interface PasswordChangeDialogProps {
  open: boolean
  onClose: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function PasswordChangeDialog({
  open,
  ...formProps
}: PasswordChangeDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('password.change.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      <PasswordChangeForm {...formProps} onBusyChange={setBusy} />
    </PasswordDialog>
  )
}

function PasswordChangeForm({
  onClose,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
}: Omit<PasswordChangeDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const {
    form,
    onSubmit,
    onInvalid,
    passwordMismatch,
    clearPasswordMismatch,
    networkError,
  } = useChangePasswordForm({ onClose, onAccountStale, onUnauthorized })
  const isSubmitting = form.formState.isSubmitting

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit, onInvalid)}
        className="flex flex-col gap-4"
      >
        <FormField
          control={form.control}
          name="currentPassword"
          render={({ field, fieldState }) => {
            const showMismatch = passwordMismatch && !fieldState.error
            const hasError = !!fieldState.error || passwordMismatch
            const mismatchId = `${field.name}-mismatch`
            return (
              <FormItem>
                <FormLabel>{t('password.change.currentPassword')}</FormLabel>
                <Input
                  id={field.name}
                  type="password"
                  autoComplete="current-password"
                  state={hasError ? 'error' : 'default'}
                  aria-invalid={hasError}
                  aria-describedby={showMismatch ? mismatchId : undefined}
                  {...field}
                  onChange={(e) => {
                    clearPasswordMismatch()
                    field.onChange(e)
                  }}
                />
                {showMismatch ? (
                  <span
                    id={mismatchId}
                    role="alert"
                    className="text-destructive text-sm block min-h-5"
                  >
                    {t('password.errors.passwordMismatch')}
                  </span>
                ) : (
                  <FormMessage />
                )}
              </FormItem>
            )
          }}
        />
        <NewPasswordFormField
          control={form.control}
          name="newPassword"
          label={t('password.change.newPassword')}
        />
        {networkError && <NetworkErrorAlert />}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={isSubmitting}
          >
            {t('password.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('password.change.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
