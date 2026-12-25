import type { ReactNode } from 'react'
import {
  Alert,
  AlertDescription,
  Button,
  Form,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Loading,
  Text,
} from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useSSOLinkCancel } from '../hooks/useSSOLinkCancel'
import {
  type SSOLinkRefetchResult,
  useSSOLinkForm,
} from '../hooks/useSSOLinkForm'
import { SSOLinkExpiredError, useSSOLinkQuery } from '../hooks/useSSOLinkQuery'

interface SSOLinkPageProps {
  onLinked: () => void
  onCancelled: () => void
}

const CONTAINER_CLASS = 'flex flex-col gap-4 max-w-sm mx-auto mt-16'

function LinkUnavailable({ children }: { children: ReactNode }) {
  const { t } = useTranslation('auth')
  return (
    <div className={CONTAINER_CLASS}>
      <Text variant="h2">{t('sso.link.title')}</Text>
      <Alert variant="destructive">
        <AlertDescription>{children}</AlertDescription>
      </Alert>
      <Link
        to="/login"
        className="text-sm text-primary underline-offset-4 hover:underline"
      >
        {t('sso.link.backToLogin')}
      </Link>
    </div>
  )
}

interface SSOLinkFormProps extends SSOLinkPageProps {
  email: string
  twoFactorEnabled: boolean
  refetchLink: () => Promise<SSOLinkRefetchResult>
}

function ServerErrorMessage({ children }: { children: ReactNode }) {
  return (
    <span className="text-destructive text-sm block min-h-5">{children}</span>
  )
}

function SSOLinkForm({
  email,
  twoFactorEnabled,
  refetchLink,
  onLinked,
  onCancelled,
}: SSOLinkFormProps) {
  const { t } = useTranslation('auth')
  const { form, onSubmit, ended, serverError, notice, clearServerError } =
    useSSOLinkForm({ twoFactorEnabled, refetchLink, onLinked })
  // The mismatch concerns both inputs and goes under the last one; the other
  // errors stay under the password as in SPEC-012.
  const codeServerError =
    serverError === 'passwordOrCodeMismatch' ? serverError : null
  const passwordServerError = codeServerError === null ? serverError : null
  const { cancel, isCancelling } = useSSOLinkCancel(onCancelled)

  switch (ended) {
    case 'expired':
      return <LinkUnavailable>{t('sso.link.errors.expired')}</LinkUnavailable>
    case 'emailAnotherMethod':
      return (
        <LinkUnavailable>{t('sso.errors.emailAnotherMethod')}</LinkUnavailable>
      )
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className={CONTAINER_CLASS}>
        <Text variant="h2">{t('sso.link.title')}</Text>
        <Text>{t('sso.link.description', { email })}</Text>
        {notice && (
          <Alert>
            <AlertDescription>{t(`sso.link.${notice}Notice`)}</AlertDescription>
          </Alert>
        )}
        <FormField
          control={form.control}
          name="password"
          render={({ field, fieldState }) => {
            const hasError = !!fieldState.error || serverError !== null
            return (
              <FormItem>
                <FormLabel>{t('fields.password')}</FormLabel>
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
                {passwordServerError && !fieldState.error ? (
                  <ServerErrorMessage>
                    {t(`sso.link.errors.${passwordServerError}`)}
                  </ServerErrorMessage>
                ) : (
                  <FormMessage />
                )}
              </FormItem>
            )
          }}
        />
        {twoFactorEnabled && (
          <>
            <Text>{t('sso.link.twoFactorGuide')}</Text>
            <FormField
              control={form.control}
              name="code"
              render={({ field, fieldState }) => {
                const hasError = !!fieldState.error || codeServerError !== null
                return (
                  <FormItem>
                    <FormLabel>{t('sso.link.codeLabel')}</FormLabel>
                    <Input
                      id={field.name}
                      type="text"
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
                    {codeServerError && !fieldState.error ? (
                      <ServerErrorMessage>
                        {t(`sso.link.errors.${codeServerError}`)}
                      </ServerErrorMessage>
                    ) : (
                      <FormMessage />
                    )}
                  </FormItem>
                )
              }}
            />
          </>
        )}
        <Button
          type="submit"
          variant="primary"
          loading={form.formState.isSubmitting}
          disabled={isCancelling}
        >
          {t('sso.link.submitButton')}
        </Button>
        <Button
          type="button"
          variant="link"
          onClick={() => void cancel()}
          disabled={isCancelling || form.formState.isSubmitting}
        >
          {t('sso.link.cancel')}
        </Button>
      </form>
    </Form>
  )
}

export default function SSOLinkPage(props: SSOLinkPageProps) {
  const { t } = useTranslation('auth')
  const query = useSSOLinkQuery()

  if (query.isPending) {
    return (
      <div className="mt-16">
        <Loading label={t('sso.link.loading')} />
      </div>
    )
  }
  // After the first fetch, a failed refetch must not replace the form and the
  // password typed in it; the form reports the refetch result itself.
  if (query.isError && query.data === undefined) {
    return (
      <LinkUnavailable>
        {query.error instanceof SSOLinkExpiredError
          ? t('sso.link.errors.expired')
          : t('sso.link.errors.network')}
      </LinkUnavailable>
    )
  }
  const refetchLink = async (): Promise<SSOLinkRefetchResult> => {
    const result = await query.refetch()
    if (result.error instanceof SSOLinkExpiredError) {
      return 'expired'
    }
    // A link whose two-factor authentication was turned off again in the
    // meantime is accepted with the password alone on the next submit.
    return result.isSuccess && result.data.twoFactorEnabled
      ? 'twoFactorEnabled'
      : 'failed'
  }
  return (
    <SSOLinkForm
      email={query.data.email}
      twoFactorEnabled={query.data.twoFactorEnabled}
      refetchLink={refetchLink}
      {...props}
    />
  )
}
