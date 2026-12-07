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
import { useSSOLinkForm } from '../hooks/useSSOLinkForm'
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

function SSOLinkForm({
  email,
  onLinked,
  onCancelled,
}: SSOLinkPageProps & { email: string }) {
  const { t } = useTranslation('auth')
  const { form, onSubmit, ended, serverError, clearServerError } =
    useSSOLinkForm(onLinked)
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
                {serverError && !fieldState.error ? (
                  <span className="text-destructive text-sm block min-h-5">
                    {t(`sso.link.errors.${serverError}`)}
                  </span>
                ) : (
                  <FormMessage />
                )}
              </FormItem>
            )
          }}
        />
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
  if (query.isError) {
    return (
      <LinkUnavailable>
        {query.error instanceof SSOLinkExpiredError
          ? t('sso.link.errors.expired')
          : t('sso.link.errors.network')}
      </LinkUnavailable>
    )
  }
  return <SSOLinkForm email={query.data.email} {...props} />
}
