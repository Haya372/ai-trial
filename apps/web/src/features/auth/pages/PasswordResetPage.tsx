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
  Text,
} from '@repo/ui'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { usePasswordResetForm } from '../hooks/usePasswordResetForm'
import { usePasswordResetToken } from '../hooks/usePasswordResetToken'

interface PasswordResetPageProps {
  onSuccess?: () => void
}

const LINK_CLASS = 'text-sm text-primary underline-offset-4 hover:underline'

function BackToLoginLink() {
  const { t } = useTranslation('auth')
  return (
    <Link to="/login" className={LINK_CLASS}>
      {t('passwordReset.backToLogin')}
    </Link>
  )
}

function LinkUnavailable({
  variant,
  children,
}: {
  variant: 'warning' | 'destructive'
  children: ReactNode
}) {
  const { t } = useTranslation('auth')
  return (
    <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
      <Text variant="h2">{t('passwordReset.title')}</Text>
      <Alert variant={variant}>
        <AlertDescription>{children}</AlertDescription>
      </Alert>
      <Link to="/password-reset/request" className={LINK_CLASS}>
        {t('passwordReset.requestAgainLink')}
      </Link>
      <BackToLoginLink />
    </div>
  )
}

function PasswordResetForm({
  token,
  onSuccess,
}: {
  token: string
  onSuccess?: () => void
}) {
  const { t } = useTranslation('auth')
  const { form, onSubmit, isLinkInvalid } = usePasswordResetForm(
    token,
    onSuccess,
  )

  if (isLinkInvalid) {
    return (
      <LinkUnavailable variant="destructive">
        {t('passwordReset.linkInvalid')}
      </LinkUnavailable>
    )
  }

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-4 max-w-sm mx-auto mt-16"
      >
        <Text variant="h2">{t('passwordReset.title')}</Text>
        <Text>{t('passwordReset.description')}</Text>
        <FormField
          control={form.control}
          name="password"
          render={({ field, fieldState }) => (
            <FormItem>
              <FormLabel>{t('fields.newPassword')}</FormLabel>
              <Input
                id={field.name}
                type="password"
                autoComplete="new-password"
                state={fieldState.error ? 'error' : 'default'}
                aria-invalid={!!fieldState.error}
                aria-describedby={`${field.name}-hint`}
                {...field}
              />
              <div id={`${field.name}-hint`}>
                <Text variant="caption">{t('passwordReset.passwordHint')}</Text>
              </div>
              <FormMessage />
            </FormItem>
          )}
        />
        <Button
          type="submit"
          variant="primary"
          loading={form.formState.isSubmitting}
        >
          {t('passwordReset.submitButton')}
        </Button>
        <BackToLoginLink />
      </form>
    </Form>
  )
}

export default function PasswordResetPage({
  onSuccess,
}: PasswordResetPageProps) {
  const { t } = useTranslation('auth')
  const token = usePasswordResetToken()

  if (token === null) {
    return (
      <LinkUnavailable variant="warning">
        {t('passwordReset.missingToken')}
      </LinkUnavailable>
    )
  }

  return <PasswordResetForm token={token} onSuccess={onSuccess} />
}
