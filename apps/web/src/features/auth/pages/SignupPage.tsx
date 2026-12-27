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
import { SSOErrorAlert } from '../components/SSOErrorAlert'
import { SSOLoginSection } from '../components/SSOLoginSection'
import { useSSOLogin } from '../hooks/useSSOLogin'
import { useSignupForm } from '../hooks/useSignupForm'

interface SignupPageProps {
  onSuccess?: () => void
  // Only a value to follow (SPEC-015); the route drops any other.
  redirect?: string
}

export default function SignupPage({ onSuccess, redirect }: SignupPageProps) {
  const { t } = useTranslation('auth')
  const { form, onSubmit } = useSignupForm(onSuccess)
  const sso = useSSOLogin(undefined, redirect)

  return (
    <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
      <Text variant="h2">{t('signup.title')}</Text>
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
          <FormField
            control={form.control}
            name="displayName"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('fields.displayName')}</FormLabel>
                <Input id={field.name} type="text" {...field} />
                <FormMessage />
              </FormItem>
            )}
          />
          <Button
            type="submit"
            variant="primary"
            loading={form.formState.isSubmitting}
          >
            {t('signup.submitButton')}
          </Button>
          <Link
            to="/login"
            search={redirect ? { redirect } : {}}
            className="text-sm text-primary underline-offset-4 hover:underline"
          >
            {t('signup.loginLink')}
          </Link>
        </form>
      </Form>
      <SSOLoginSection isRedirecting={sso.isRedirecting} onStart={sso.start} />
    </div>
  )
}
