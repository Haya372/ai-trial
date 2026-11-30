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
import { usePasswordResetRequestForm } from '../hooks/usePasswordResetRequestForm'

export default function PasswordResetRequestPage() {
  const { t } = useTranslation('auth')
  const { form, onSubmit, isSubmitted } = usePasswordResetRequestForm()

  const backToLoginLink = (
    <Link
      to="/login"
      className="text-sm text-primary underline-offset-4 hover:underline"
    >
      {t('passwordResetRequest.backToLogin')}
    </Link>
  )

  if (isSubmitted) {
    return (
      <div className="flex flex-col gap-4 max-w-sm mx-auto mt-16">
        <Text variant="h2">{t('passwordResetRequest.title')}</Text>
        <Alert variant="success">
          <AlertDescription>
            {t('passwordResetRequest.completed')}
          </AlertDescription>
        </Alert>
        {backToLoginLink}
      </div>
    )
  }

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-4 max-w-sm mx-auto mt-16"
      >
        <Text variant="h2">{t('passwordResetRequest.title')}</Text>
        <Text>{t('passwordResetRequest.description')}</Text>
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
        <Button
          type="submit"
          variant="primary"
          loading={form.formState.isSubmitting}
        >
          {t('passwordResetRequest.submitButton')}
        </Button>
        {backToLoginLink}
      </form>
    </Form>
  )
}
