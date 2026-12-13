import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Form,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Text,
} from '@repo/ui'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useIdpReauth } from '../hooks/useIdpReauth'
import { useReauthPasswordForm } from '../hooks/useReauthPasswordForm'
import type { ReauthOperation } from '../reauth'

interface ReauthDialogProps {
  operation: ReauthOperation | null
  hasPassword: boolean
  expired: boolean
  onCancel: () => void
  onReauthenticated: () => void
  /**
   * Called on PASSWORD_NOT_SET or PASSWORD_SET: hasPassword is stale (changed
   * in another tab), and the body must switch to match the server (SPEC-014).
   */
  onAccountStale: () => void
  onUnauthorized: () => void
}

interface ReauthBodyProps {
  onCancel: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
  /** Keeps the dialog open while a request is in flight. */
  onBusyChange: (busy: boolean) => void
}

export default function ReauthDialog({
  operation,
  hasPassword,
  expired,
  onCancel,
  onReauthenticated,
  onAccountStale,
  onUnauthorized,
}: ReauthDialogProps) {
  const { t } = useTranslation('account')
  const [busy, setBusy] = useState(false)
  const bodyProps: ReauthBodyProps = {
    onCancel,
    onAccountStale,
    onUnauthorized,
    onBusyChange: setBusy,
  }

  return (
    <Dialog
      open={operation !== null}
      onOpenChange={(open) => {
        // Escape and outside clicks still request a close while sending or
        // redirecting. Ignore them: the request could still succeed after the
        // user cancelled (reauthenticating, or leaving for the IdP).
        if (!open && !busy) onCancel()
      }}
    >
      <DialogContent>
        {operation !== null && (
          <>
            <DialogHeader>
              <DialogTitle>{t('reauth.title')}</DialogTitle>
            </DialogHeader>
            {expired && (
              <Alert variant="destructive">
                <AlertDescription>{t('reauth.expired')}</AlertDescription>
              </Alert>
            )}
            {hasPassword ? (
              <PasswordReauthForm
                {...bodyProps}
                onReauthenticated={onReauthenticated}
              />
            ) : (
              <IdpReauthPanel {...bodyProps} operation={operation} />
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}

function PasswordReauthForm({
  onCancel,
  onReauthenticated,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
}: ReauthBodyProps & { onReauthenticated: () => void }) {
  const { t } = useTranslation('account')
  const { form, onSubmit, serverError, clearServerError } =
    useReauthPasswordForm({
      onReauthenticated,
      onPasswordNotSet: onAccountStale,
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
        <Text>{t('reauth.password.description')}</Text>
        <FormField
          control={form.control}
          name="password"
          render={({ field, fieldState }) => {
            const hasError = !!fieldState.error || serverError !== null
            return (
              <FormItem>
                <FormLabel>{t('reauth.password.label')}</FormLabel>
                <Input
                  id={field.name}
                  type="password"
                  autoComplete="current-password"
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
                    {t(`reauth.password.errors.${serverError}`)}
                  </span>
                ) : (
                  <FormMessage />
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
            {t('reauth.cancel')}
          </Button>
          <Button type="submit" variant="primary" loading={isSubmitting}>
            {t('reauth.password.submit')}
          </Button>
        </DialogFooter>
      </form>
    </Form>
  )
}

function IdpReauthPanel({
  operation,
  onCancel,
  onAccountStale,
  onUnauthorized,
  onBusyChange,
}: ReauthBodyProps & { operation: ReauthOperation }) {
  const { t } = useTranslation('account')
  const { start, isRedirecting, startFailed } = useIdpReauth(operation, {
    onPasswordSet: onAccountStale,
    onUnauthorized,
  })

  useBusyReport(isRedirecting, onBusyChange)

  return (
    <div className="flex flex-col gap-4">
      <Text>{t('reauth.idp.description')}</Text>
      {startFailed && (
        <Alert variant="destructive">
          <AlertDescription>{t('reauth.idp.startFailed')}</AlertDescription>
        </Alert>
      )}
      <DialogFooter>
        <Button
          type="button"
          variant="outline"
          onClick={onCancel}
          disabled={isRedirecting}
        >
          {t('reauth.cancel')}
        </Button>
        <Button
          type="button"
          variant="primary"
          onClick={() => void start()}
          disabled={isRedirecting}
        >
          {isRedirecting ? t('reauth.idp.redirecting') : t('reauth.idp.button')}
        </Button>
      </DialogFooter>
    </div>
  )
}

// The busy flags live in the bodies' hooks, while the Dialog that must ignore
// close requests is the parent. isRedirecting stays true after a successful
// start and turns false on a bfcache restore, which a wrapper around the click
// handler could not follow.
function useBusyReport(busy: boolean, onBusyChange: (busy: boolean) => void) {
  useEffect(() => {
    onBusyChange(busy)
    return () => onBusyChange(false)
  }, [busy, onBusyChange])
}
