import {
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
import { ServerErrorMessage } from '../components/ServerErrorMessage'
import { useTwoFactorLoginForm } from '../hooks/useTwoFactorLoginForm'

interface TwoFactorLoginPageProps {
  onSuccess: () => void
  onExpired: () => void
}

export default function TwoFactorLoginPage({
  onSuccess,
  onExpired,
}: TwoFactorLoginPageProps) {
  const { t } = useTranslation('auth')
  const {
    form,
    method,
    toggleMethod,
    onSubmit,
    serverError,
    clearServerError,
  } = useTwoFactorLoginForm({ onSuccess, onExpired })

  const isAuthenticator = method === 'authenticator'
  const description = isAuthenticator
    ? t('login.twoFactor.authenticatorDescription')
    : t('login.twoFactor.recoveryDescription')
  const label = isAuthenticator
    ? t('login.twoFactor.authenticatorLabel')
    : t('login.twoFactor.recoveryLabel')
  const toggleLabel = isAuthenticator
    ? t('login.twoFactor.useRecovery')
    : t('login.twoFactor.useAuthenticator')

  return (
    <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
      <Text variant="h2">{t('login.twoFactor.title')}</Text>
      <Text>{description}</Text>
      <Form {...form}>
        <form
          onSubmit={form.handleSubmit(onSubmit)}
          className="flex flex-col gap-4"
        >
          <FormField
            control={form.control}
            name="code"
            render={({ field, fieldState }) => {
              const hasError = !!fieldState.error || serverError !== null
              return (
                <FormItem>
                  <FormLabel>{label}</FormLabel>
                  {isAuthenticator ? (
                    <Input
                      id="code"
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
                  ) : (
                    <Input
                      id="code"
                      type="text"
                      autoComplete="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      state={hasError ? 'error' : 'default'}
                      aria-invalid={hasError}
                      {...field}
                      onChange={(e) => {
                        clearServerError()
                        field.onChange(e)
                      }}
                    />
                  )}
                  {serverError && !fieldState.error ? (
                    <ServerErrorMessage>
                      {t(`login.twoFactor.errors.${serverError}`)}
                    </ServerErrorMessage>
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
          >
            {t('login.twoFactor.submitButton')}
          </Button>
          <Button
            type="button"
            variant="link"
            onClick={toggleMethod}
            disabled={form.formState.isSubmitting}
          >
            {toggleLabel}
          </Button>
          <Link
            to="/login"
            className="text-sm text-primary underline-offset-4 hover:underline"
          >
            {t('login.twoFactor.backToLogin')}
          </Link>
        </form>
      </Form>
    </div>
  )
}
