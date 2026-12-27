import type {
  completeTwoFactorLoginResponse,
  UserResponse,
} from '../../api/generated'

export type TwoFactorLoginMethod = 'authenticator' | 'recovery'

export type TwoFactorLoginOutcome =
  | { kind: 'loggedIn'; user: UserResponse; recoveryCodeRemaining?: number }
  | { kind: 'mismatch' }
  | { kind: 'expired' }
  | { kind: 'failed' }

export function toTwoFactorLoginOutcome(
  res: completeTwoFactorLoginResponse,
): TwoFactorLoginOutcome {
  switch (res.status) {
    case 200: {
      const { id, email, displayName, recoveryCodeRemaining } = res.data
      const user: UserResponse = { id, email, displayName }
      return recoveryCodeRemaining !== undefined
        ? { kind: 'loggedIn', user, recoveryCodeRemaining }
        : { kind: 'loggedIn', user }
    }
    case 401:
      return { kind: 'mismatch' }
    case 410:
      return { kind: 'expired' }
    default:
      return { kind: 'failed' }
  }
}
