import type { TFunction } from 'i18next'
import {
  ConflictErrorResponseCode,
  InternalErrorResponseCode,
  UnauthorizedErrorResponseCode,
  ValidationErrorDetailCode,
  type ValidationErrorResponse,
  ValidationErrorResponseCode,
} from '../../api/generated'
import { hasErrorCode, mapErrorToMessage } from '../../lib/errorMessage'

type AuthTFunction = TFunction<['auth', 'common']>

export function getLoginErrorMessage(error: unknown, t: AuthTFunction): string {
  return mapErrorToMessage(
    error,
    t,
    {
      [UnauthorizedErrorResponseCode.UNAUTHORIZED]: 'login.errors.unauthorized',
      [ValidationErrorResponseCode.VALIDATION_ERROR]:
        'common:errors.validationError',
      [InternalErrorResponseCode.INTERNAL_ERROR]: 'common:errors.internalError',
    },
    'login.errors.fallback',
  )
}

export function getSignupErrorMessage(
  error: unknown,
  t: AuthTFunction,
): string {
  return mapErrorToMessage(
    error,
    t,
    {
      [ConflictErrorResponseCode.CONFLICT]: 'signup.errors.conflict',
      [ValidationErrorResponseCode.VALIDATION_ERROR]:
        'common:errors.validationError',
      [InternalErrorResponseCode.INTERNAL_ERROR]: 'common:errors.internalError',
    },
    'signup.errors.fallback',
  )
}

export function getPasswordResetRequestErrorMessage(
  error: unknown,
  t: AuthTFunction,
): string {
  return mapErrorToMessage(
    error,
    t,
    {
      [ValidationErrorResponseCode.VALIDATION_ERROR]:
        'common:errors.validationError',
      [InternalErrorResponseCode.INTERNAL_ERROR]: 'common:errors.internalError',
    },
    'passwordResetRequest.errors.fallback',
  )
}

export function readPasswordResetToken(hash: string): string | null {
  return new URLSearchParams(hash.slice(1)).get('token') || null
}

export function getPasswordResetErrorMessage(
  error: unknown,
  t: AuthTFunction,
): string {
  return mapErrorToMessage(
    error,
    t,
    {
      [ValidationErrorResponseCode.VALIDATION_ERROR]:
        'common:errors.validationError',
      [InternalErrorResponseCode.INTERNAL_ERROR]: 'common:errors.internalError',
    },
    'passwordReset.errors.fallback',
  )
}

const passwordDetailCodeToKey = {
  [ValidationErrorDetailCode.TOO_SHORT]: 'validation.passwordMinLength',
  [ValidationErrorDetailCode.TOO_LONG]: 'validation.passwordResetMaxLength',
  [ValidationErrorDetailCode.INVALID_CHARACTER]:
    'validation.passwordInvalidCharacter',
  [ValidationErrorDetailCode.INSUFFICIENT_COMPLEXITY]:
    'validation.passwordInsufficientComplexity',
} as const satisfies Partial<Record<ValidationErrorDetailCode, string>>

export function getPasswordResetFieldError(
  error: unknown,
  t: AuthTFunction,
  field = 'password',
): string | null {
  if (
    !hasErrorCode(error) ||
    error.code !== ValidationErrorResponseCode.VALIDATION_ERROR
  ) {
    return null
  }
  const details = (error as Partial<ValidationErrorResponse>).details ?? []
  for (const detail of details) {
    if (detail.field === field && detail.code in passwordDetailCodeToKey) {
      return t(
        passwordDetailCodeToKey[
          detail.code as keyof typeof passwordDetailCodeToKey
        ],
      )
    }
  }
  return null
}
