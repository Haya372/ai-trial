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
import { QRCodeSVG } from 'qrcode.react'
import { useTranslation } from 'react-i18next'
import { useBusyReport } from '../hooks/useBusyReport'
import { useEnableTwoFactorForm } from '../hooks/useEnableTwoFactorForm'
import { formatTotpSecret } from '../utils'

interface TwoFactorRegistrationFormProps {
  secret: string
  otpauthUri: string
  onEnabled: (recoveryCodes: string[]) => void
  onAlreadyEnabled: () => void
  onAccountStale: () => void
  onRestart: () => void
  onCancel: () => void
  onUnauthorized: () => void
  onBusyChange: (busy: boolean) => void
}

export default function TwoFactorRegistrationForm({
  secret,
  otpauthUri,
  onEnabled,
  onAlreadyEnabled,
  onAccountStale,
  onRestart,
  onCancel,
  onUnauthorized,
  onBusyChange,
}: TwoFactorRegistrationFormProps) {
  const { t } = useTranslation('account')
  const { form, onSubmit, serverError, clearServerError } =
    useEnableTwoFactorForm({
      onEnabled,
      onAlreadyEnabled,
      onAccountStale,
      onUnauthorized,
    })
  const isSubmitting = form.formState.isSubmitting

  useBusyReport(isSubmitting, onBusyChange)

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-4"
      >
        <Text>{t('twoFactor.enable.scanQr')}</Text>
        {/* Rendered in the browser so that the secret never leaves it (ADR-053). */}
        <QRCodeSVG
          value={otpauthUri}
          title={t('twoFactor.enable.qrTitle')}
          size={176}
          marginSize={2}
        />
        <Text>{t('twoFactor.enable.manualKey')}</Text>
        <code className="font-mono break-all">{formatTotpSecret(secret)}</code>
        <Text>{t('twoFactor.enable.enterCode')}</Text>
        <FormField
          control={form.control}
          name="code"
          render={({ field, fieldState }) => {
            const hasError = !!fieldState.error || serverError !== null
            return (
              <FormItem>
                <FormLabel>{t('twoFactor.enable.code.label')}</FormLabel>
                <Input
                  id={field.name}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  state={hasError ? 'error' : 'default'}
                  aria-invalid={hasError}
                  {...field}
                  onChange={(e) => {
                    clearServerError()
                    field.onChange(e)
                  }}
                />
                {serverError && !fieldState.error ? (
                  <span className="text-destructive text-sm block min-h-5">
                    {t(`twoFactor.enable.errors.${serverError}`)}
                  </span>
                ) : (
                  <FormMessage />
                )}
                {serverError === 'expired' && (
                  <Button type="button" variant="outline" onClick={onRestart}>
                    {t('twoFactor.enable.regenerate')}
                  </Button>
                )}
              </FormItem>
            )
          }}
        />
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onCancel}
            disabled={isSubmitting}
          >
            {t('twoFactor.enable.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('twoFactor.enable.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}
