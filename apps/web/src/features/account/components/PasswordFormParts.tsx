import {
  Alert,
  AlertDescription,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
  Input,
  Text,
} from '@repo/ui'
import type { ReactNode } from 'react'
import type { Control, FieldValues, Path } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

interface PasswordDialogProps {
  open: boolean
  title: string
  busy: boolean
  onClose: () => void
  children: ReactNode
}

export function PasswordDialog({
  open,
  title,
  busy,
  onClose,
  children,
}: PasswordDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        // Escape and outside clicks still request a close while sending.
        // Ignore them: the request could still succeed after the user closed.
        if (!next && !busy) onClose()
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        {/* Rendered only while open so that reopening starts empty. */}
        {open && children}
      </DialogContent>
    </Dialog>
  )
}

interface NewPasswordFormFieldProps<T extends FieldValues> {
  control: Control<T>
  name: Path<T>
  label: string
}

export function NewPasswordFormField<T extends FieldValues>({
  control,
  name,
  label,
}: NewPasswordFormFieldProps<T>) {
  const { t } = useTranslation('account')
  return (
    <FormField
      control={control}
      name={name}
      render={({ field, fieldState }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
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
            <Text variant="caption">{t('password.hint')}</Text>
          </div>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function NetworkErrorAlert() {
  const { t } = useTranslation('account')
  return (
    <Alert variant="destructive">
      <AlertDescription>{t('password.errors.network')}</AlertDescription>
    </Alert>
  )
}
