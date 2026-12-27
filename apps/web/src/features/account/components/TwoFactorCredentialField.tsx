import { FormField, FormItem, FormLabel, FormMessage, Input } from '@repo/ui'
import type { HTMLAttributes } from 'react'
import type { Control, FieldValues, Path } from 'react-hook-form'

interface TwoFactorCredentialFieldProps<T extends FieldValues> {
  control: Control<T>
  name: Path<T>
  label: string
  type: 'password' | 'text'
  autoComplete: string
  inputMode?: HTMLAttributes<HTMLInputElement>['inputMode']
  /** The server rejected the password and code together. */
  mismatch: boolean
  /** Shown below this field; the other fields only turn red. */
  mismatchMessage?: string
  /**
   * Id of the mismatch message, shared by every field of the form so that
   * each one is described by the single message.
   */
  mismatchId: string
  onEdit: () => void
}

export default function TwoFactorCredentialField<T extends FieldValues>({
  control,
  name,
  label,
  type,
  autoComplete,
  inputMode,
  mismatch,
  mismatchMessage,
  mismatchId,
  onEdit,
}: TwoFactorCredentialFieldProps<T>) {
  return (
    <FormField
      control={control}
      name={name}
      render={({ field, fieldState }) => {
        const showMismatch =
          mismatch && mismatchMessage !== undefined && !fieldState.error
        const hasError = !!fieldState.error || mismatch
        return (
          <FormItem>
            <FormLabel>{label}</FormLabel>
            <Input
              id={field.name}
              type={type}
              autoComplete={autoComplete}
              inputMode={inputMode}
              state={hasError ? 'error' : 'default'}
              aria-invalid={hasError}
              aria-describedby={
                mismatch && !fieldState.error ? mismatchId : undefined
              }
              {...field}
              onChange={(e) => {
                onEdit()
                field.onChange(e)
              }}
            />
            {showMismatch ? (
              <span
                id={mismatchId}
                role="alert"
                className="text-destructive text-sm block min-h-5"
              >
                {mismatchMessage}
              </span>
            ) : (
              <FormMessage />
            )}
          </FormItem>
        )
      }}
    />
  )
}
