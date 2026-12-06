import {
  type completeSSOAuthorizationResponse,
  SSOCallbackResponseStatus,
  SSOConflictErrorResponseDetailsItemCode,
  ValidationErrorDetailCode,
} from '../../api/generated'

// The redirect URI registered with the IdP (/sso/callback) carries no
// provider, and only the mock IdP is supported for now (SPEC-012).
export const SSO_PROVIDER = 'mock'

export type SSOErrorKind =
  | 'failed'
  | 'stateInvalid'
  | 'emailUnverified'
  | 'emailAnotherMethod'
  | 'startFailed'
  | 'startRateLimited'

export type SSOCallbackParams =
  | { kind: 'none' }
  | { kind: 'error'; error: string }
  | { kind: 'code'; code: string; state: string }

export type SSOCallbackOutcome =
  | { kind: 'session' }
  | { kind: 'link' }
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

function hasDetailCode(data: unknown, code: string): boolean {
  const details = (data as { details?: { code?: unknown }[] } | null)?.details
  return Array.isArray(details) && details.some((d) => d?.code === code)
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

export type SSOCallbackDestination =
  | { to: 'calendar' }
  | { to: 'link' }
  | { to: 'login'; ssoError?: SSOErrorKind }
