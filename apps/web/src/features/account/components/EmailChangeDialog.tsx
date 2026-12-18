import {
  Button,
  DialogFooter,
  Form,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Text,
} from '@repo/ui'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useRequestEmailChangeForm } from '../hooks/useRequestEmailChangeForm'
import { PasswordDialog } from './PasswordFormParts'

interface EmailChangeDialogProps {
  open: boolean
  onClose: () => void
  /** Called when the API returns 403 REAUTH_REQUIRED. */
  onReauthRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export default function EmailChangeDialog({
  open,
  ...formProps
}: EmailChangeDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  return (
    <PasswordDialog
      open={open}
      title={t('email.change.title')}
      busy={busy}
      onClose={formProps.onClose}
    >
      <EmailChangeForm {...formProps} onBusyChange={setBusy} />
    </PasswordDialog>
  )
}

function EmailChangeForm({
  onBusyChange,
  onClose,
  ...callbacks
}: Omit<EmailChangeDialogProps, 'open'> & {
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation('account')
  const { form, onSubmit, sentTo } = useRequestEmailChangeForm({
    ...callbacks,
    onReauthRequired: callbacks.onReauthRequired,
  })
  const isSubmitting = form.formState.isSubmitting

  useBusyReport(isSubmitting, onBusyChange)

  if (sentTo !== null) {
    return (
      <div className="flex flex-col gap-4">
        <Text>{t('email.change.sent', { email: sentTo })}</Text>
        <DialogFooter>
          <Button type="button" variant="primary" onClick={onClose}>
            {t('email.change.close')}
          </Button>
        </DialogFooter>
      </div>
    )
  }

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-4"
      >
        <FormField
          control={form.control}
          name="newEmail"
          render={({ field, fieldState }) => (
            <FormItem>
              <FormLabel>{t('email.change.newEmail')}</FormLabel>
              <Input
                id={field.name}
                type="email"
                autoComplete="email"
                state={fieldState.error ? 'error' : 'default'}
                aria-invalid={!!fieldState.error}
                {...field}
              />
              <FormMessage />
            </FormItem>
          )}
        />
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            disabled={isSubmitting}
          >
            {t('email.change.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('email.change.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
