import type { TFunction } from 'i18next'
import { z } from 'zod'
import type { TwoFactorLoginMethod } from '../twoFactorLogin'

function emailField(t: TFunction<'auth'>) {
  return z
    .string()
    .min(1, t('validation.emailRequired'))
    .email(t('validation.emailInvalid'))
}

export function createLoginSchema(t: TFunction<'auth'>) {
  return z.object({
    email: emailField(t),
    password: z.string().min(1, t('validation.passwordRequired')),
  })
}

export function createSignupSchema(t: TFunction<'auth'>) {
  return z.object({
    email: emailField(t),
    password: z
      .string()
      .min(8, t('validation.passwordMinLength'))
      .max(128, t('validation.passwordMaxLength')),
    displayName: z
      .string()
      .max(50, t('validation.displayNameMaxLength'))
      .optional(),
  })
}

export function createPasswordResetRequestSchema(t: TFunction<'auth'>) {
  return z.object({ email: emailField(t) })
}

// Same order as the backend's password validation, so the first unmet
// condition shown here matches the one a 400 response would report.
export function newPasswordField(t: TFunction<'auth'>) {
  return z
    .string()
    .min(1, t('validation.passwordRequired'))
    .regex(/^[\x20-\x7E]*$/, t('validation.passwordInvalidCharacter'))
    .min(8, t('validation.passwordMinLength'))
    .max(72, t('validation.passwordResetMaxLength'))
    .refine(
      (v) =>
        /[A-Z]/.test(v) &&
        /[a-z]/.test(v) &&
        /[0-9]/.test(v) &&
        /[^A-Za-z0-9]/.test(v),
      t('validation.passwordInsufficientComplexity'),
    )
}

export function createPasswordResetSchema(t: TFunction<'auth'>) {
  return z.object({ password: newPasswordField(t) })
}

const AUTHENTICATOR_CODE_PATTERN = /^\d{6}$/

export function createTwoFactorLoginSchema(
  t: TFunction<'auth'>,
  method: TwoFactorLoginMethod,
) {
  return z.object({
    code:
      method === 'authenticator'
        ? z
            .string()
            .trim()
            .regex(AUTHENTICATOR_CODE_PATTERN, t('validation.codeInvalid'))
        : z.string().trim().min(1, t('validation.recoveryCodeRequired')),
  })
}

export type TwoFactorLoginFormValues = z.infer<
  ReturnType<typeof createTwoFactorLoginSchema>
>

// The code is checked only when the account has two-factor authentication
// enabled; otherwise the field is not shown and the server ignores it.
export function createSSOLinkSchema(
  t: TFunction<'auth'>,
  twoFactorEnabled: boolean,
) {
  return z.object({
    password: z.string().min(1, t('validation.passwordRequired')),
    code: twoFactorEnabled
      ? z
          .string()
          .trim()
          .min(1, t('validation.codeRequired'))
          .regex(AUTHENTICATOR_CODE_PATTERN, t('validation.codeInvalid'))
      : z.string(),
  })
}

export type LoginFormValues = z.infer<ReturnType<typeof createLoginSchema>>
export type SignupFormValues = z.infer<ReturnType<typeof createSignupSchema>>
export type PasswordResetRequestFormValues = z.infer<
  ReturnType<typeof createPasswordResetRequestSchema>
>
export type PasswordResetFormValues = z.infer<
  ReturnType<typeof createPasswordResetSchema>
>
export type SSOLinkFormValues = z.infer<ReturnType<typeof createSSOLinkSchema>>
