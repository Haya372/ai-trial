import { ReauthRequiredErrorResponseCode } from '../../api/generated'

export type { ReauthOperation } from '../../lib/reauthStorage'

/**
 * Errors that the SSO callback passes to the account settings page. Kept equal
 * to SSOReauthErrorKind in features/auth/sso.ts; the route type-checks them.
 */
export type ReauthCallbackError =
  | 'expired'
  | 'identityMismatch'
  | 'stale'
  | 'passwordSet'
  | 'failed'

// Only decides whether to skip the reauth dialog; the operation APIs check
// the expiry on the server (SPEC-014). Exactly at the expiry counts as
// expired.
export function isReauthenticated(
  reauthenticatedUntil: string | undefined,
  now: number,
): boolean {
  // Date.parse returns NaN for an empty or invalid string, and any comparison
  // with NaN is false, so a missing expiry counts as not reauthenticated.
  return now < Date.parse(reauthenticatedUntil ?? '')
}

export function isReauthRequired(res: {
  status: number
  data: unknown
}): boolean {
  return (
    res.status === 403 &&
    (res.data as { code?: unknown } | null)?.code ===
      ReauthRequiredErrorResponseCode.REAUTH_REQUIRED
  )
}
