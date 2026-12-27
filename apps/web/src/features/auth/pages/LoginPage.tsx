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
import {
  LoginNoticeAlert,
  type LoginNoticeKind,
} from '../components/LoginNoticeAlert'
import { SSOErrorAlert } from '../components/SSOErrorAlert'
import { SSOLoginSection } from '../components/SSOLoginSection'
import { useLoginForm } from '../hooks/useLoginForm'
import { useSSOLogin } from '../hooks/useSSOLogin'
import type { SSOErrorKind } from '../sso'

interface LoginPageProps {
  onSuccess?: () => void
  onTwoFactorRequired?: () => void
  initialSSOError?: SSOErrorKind
  initialNotice?: LoginNoticeKind
  // Only a value to follow (SPEC-015); the route drops any other.
  redirect?: string
}

export default function LoginPage({
  onSuccess,
  onTwoFactorRequired,
  initialSSOError,
  initialNotice,
  redirect,
}: LoginPageProps) {
  const { t } = useTranslation('auth')
  const { form, onSubmit } = useLoginForm({ onSuccess, onTwoFactorRequired })
  const sso = useSSOLogin(initialSSOError, redirect)

  return (
    <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
      <Text variant="h2">{t('login.title')}</Text>
      {initialNotice && <LoginNoticeAlert kind={initialNotice} />}
      {sso.error && <SSOErrorAlert kind={sso.error} />}
      <Form {...form}>
        <form
          onSubmit={form.handleSubmit(onSubmit)}
          className="flex flex-col gap-4"
        >
          <FormField
            control={form.control}
            name="email"
            render={({ field, fieldState }) => (
              <FormItem>
                <FormLabel>{t('fields.email')}</FormLabel>
                <Input
                  id={field.name}
                  type="email"
                  state={fieldState.error ? 'error' : 'default'}
                  aria-invalid={!!fieldState.error}
                  {...field}
                />
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="password"
            render={({ field, fieldState }) => (
              <FormItem>
                <FormLabel>{t('fields.password')}</FormLabel>
                <Input
                  id={field.name}
                  type="password"
                  state={fieldState.error ? 'error' : 'default'}
                  aria-invalid={!!fieldState.error}
                  {...field}
                />
                <FormMessage />
              </FormItem>
            )}
          />
          <Button
            type="submit"
            variant="primary"
            loading={form.formState.isSubmitting}
          >
            {t('login.submitButton')}
          </Button>
          <Link
            to="/password-reset/request"
            className="text-sm text-primary underline-offset-4 hover:underline"
          >
            {t('login.forgotPasswordLink')}
          </Link>
          <Link
            to="/signup"
            search={redirect ? { redirect } : {}}
            className="text-sm text-primary underline-offset-4 hover:underline"
          >
            {t('login.signupLink')}
          </Link>
        </form>
      </Form>
      <SSOLoginSection isRedirecting={sso.isRedirecting} onStart={sso.start} />
    </div>
  )
}
