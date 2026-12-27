import {
  type completeSSOAuthorizationResponse,
  type completeSSOLinkResponse,
  SSOAuthorizationReauthConflictErrorResponseDetailsItemCode,
  SSOCallbackResponseStatus,
  SSOConflictErrorResponseDetailsItemCode,
  type UserResponse,
  ValidationErrorDetailCode,
} from '../../api/generated'
import { hasDetailCode } from '../../lib/errorMessage'
import type { ReauthOperation } from '../../lib/reauthStorage'

export type SSOErrorKind =
  | 'failed'
  | 'stateInvalid'
  | 'emailUnverified'
  | 'emailAnotherMethod'
  | 'startFailed'
  | 'startRateLimited'

/**
 * Errors of a reauthentication shown on the account settings page. Kept equal
 * to ReauthCallbackError in features/account/reauth.ts, which the route passes
 * them to through the history state.
 */
type SSOReauthErrorKind =
  'expired' | 'identityMismatch' | 'stale' | 'passwordSet' | 'failed'

export type SSOCallbackParams =
  | { kind: 'none' }
  | { kind: 'error'; error: string }
  | { kind: 'code'; code: string; state: string }

export type SSOCallbackOutcome =
  | { kind: 'session' }
  | { kind: 'link' }
  | { kind: 'reauthenticated' }
  | { kind: 'login'; ssoError?: SSOErrorKind }

export type SSOReauthCallbackOutcome =
  | { kind: 'session' }
  | { kind: 'link' }
  | { kind: 'reauthenticated' }
  | { kind: 'account'; reauthError: SSOReauthErrorKind }
  | { kind: 'login'; ssoError?: SSOErrorKind }

export function readSSOCallbackParams(search: string): SSOCallbackParams {
  const params = new URLSearchParams(search)
  const error = params.get('error')
  if (error) {
    return { kind: 'error', error }
  }
  const code = params.get('code')
  const state = params.get('state')
  if (!code || !state) {
    return { kind: 'none' }
  }
  return { kind: 'code', code, state }
}

const failed: SSOCallbackOutcome = { kind: 'login', ssoError: 'failed' }

export function toSSOCallbackOutcome(
  res: completeSSOAuthorizationResponse,
): SSOCallbackOutcome {
  switch (res.status) {
    case 200:
      switch (res.data.status) {
        case SSOCallbackResponseStatus.logged_in:
        case SSOCallbackResponseStatus.registered:
          return { kind: 'session' }
        case SSOCallbackResponseStatus.link_required:
          return { kind: 'link' }
        case SSOCallbackResponseStatus.reauthenticated:
          return { kind: 'reauthenticated' }
        default:
          return failed
      }
    case 400:
      if (
        hasDetailCode(res.data, ValidationErrorDetailCode.SSO_STATE_INVALID)
      ) {
        return { kind: 'login', ssoError: 'stateInvalid' }
      }
      if (
        hasDetailCode(res.data, ValidationErrorDetailCode.SSO_EMAIL_UNVERIFIED)
      ) {
        return { kind: 'login', ssoError: 'emailUnverified' }
      }
      return failed
    case 409:
      if (
        hasDetailCode(
          res.data,
          SSOConflictErrorResponseDetailsItemCode.SSO_EMAIL_ANOTHER_METHOD,
        )
      ) {
        return { kind: 'login', ssoError: 'emailAnotherMethod' }
      }
      return failed
    default:
      return failed
  }
}

const reauthFailed: SSOReauthCallbackOutcome = {
  kind: 'account',
  reauthError: 'failed',
}

// Used when the tab started a reauthentication. A status returned by the
// server still wins over the purpose (SPEC-014).
export function toSSOReauthCallbackOutcome(
  res: completeSSOAuthorizationResponse,
): SSOReauthCallbackOutcome {
  switch (res.status) {
    case 200: {
      const outcome = toSSOCallbackOutcome(res)
      return outcome.kind === 'login' ? reauthFailed : outcome
    }
    case 400:
      if (
        hasDetailCode(res.data, ValidationErrorDetailCode.SSO_STATE_INVALID)
      ) {
        return { kind: 'account', reauthError: 'expired' }
      }
      if (
        hasDetailCode(
          res.data,
          ValidationErrorDetailCode.REAUTH_IDENTITY_MISMATCH,
        )
      ) {
        return { kind: 'account', reauthError: 'identityMismatch' }
      }
      if (hasDetailCode(res.data, ValidationErrorDetailCode.REAUTH_STALE)) {
        return { kind: 'account', reauthError: 'stale' }
      }
      return reauthFailed
    case 401:
      return { kind: 'login' }
    case 409:
      if (
        hasDetailCode(
          res.data,
          SSOAuthorizationReauthConflictErrorResponseDetailsItemCode.PASSWORD_SET,
        )
      ) {
        return { kind: 'account', reauthError: 'passwordSet' }
      }
      return reauthFailed
    default:
      return reauthFailed
  }
}

// redirect is a free/busy view path saved when the SSO login started
// (SPEC-015).
export type SSOCallbackDestination =
  | { to: 'calendar'; redirect?: string }
  | { to: 'link' }
  | {
      to: 'account'
      reauthError?: SSOReauthErrorKind
      reauthOperation?: ReauthOperation
    }
  | { to: 'login'; ssoError?: SSOErrorKind; redirect?: string }

export type SSOLinkSubmitOutcome =
  | { kind: 'linked'; user: UserResponse }
  | { kind: 'passwordMismatch' }
  | { kind: 'twoFactorRequired' }
  | { kind: 'expired' }
  | { kind: 'emailAnotherMethod' }
  | { kind: 'failed' }

export function toSSOLinkSubmitOutcome(
  res: completeSSOLinkResponse,
): SSOLinkSubmitOutcome {
  switch (res.status) {
    case 200:
      return { kind: 'linked', user: res.data }
    case 400:
      return hasDetailCode(
        res.data,
        ValidationErrorDetailCode.TWO_FACTOR_REQUIRED,
      )
        ? { kind: 'twoFactorRequired' }
        : { kind: 'failed' }
    case 401:
      return { kind: 'passwordMismatch' }
    case 410:
      return { kind: 'expired' }
    case 409:
      return hasDetailCode(
        res.data,
        SSOConflictErrorResponseDetailsItemCode.SSO_EMAIL_ANOTHER_METHOD,
      )
        ? { kind: 'emailAnotherMethod' }
        : { kind: 'failed' }
    default:
      return { kind: 'failed' }
  }
}
