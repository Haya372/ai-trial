// Lives in lib because the account feature writes these keys and the auth
// feature (SSO callback and SSO login) reads and clears them.

const REAUTH_OPERATIONS = [
  'emailChange',
  'passwordSetup',
  'unlinkIdentity',
  'withdrawal',
  'twoFactorEnable',
] as const

export type ReauthOperation = (typeof REAUTH_OPERATIONS)[number]

// Separate keys (SPEC-014): the purpose alone decides that the callback is a
// reauthentication, even when the operation is missing or invalid.
const PURPOSE_KEY = 'reauth.purpose'
const OPERATION_KEY = 'reauth.operation'
const REAUTH_PURPOSE = 'reauth'

// sessionStorage throws when the user blocks site data. Every access swallows
// that: with nothing stored or read, the callback falls back to the SSO login
// handling (as when the IdP returns in another tab, SPEC-014), which is safer
// than treating a login as a reauthentication.
function read(key: string): string | null {
  try {
    return window.sessionStorage.getItem(key)
  } catch {
    return null
  }
}

function write(key: string, value: string): void {
  try {
    window.sessionStorage.setItem(key, value)
  } catch {
    // See read().
  }
}

function remove(key: string): void {
  try {
    window.sessionStorage.removeItem(key)
  } catch {
    // See read().
  }
}

function isReauthOperation(value: string | null): value is ReauthOperation {
  return (REAUTH_OPERATIONS as readonly (string | null)[]).includes(value)
}

export function saveReauthState(operation: ReauthOperation): void {
  write(PURPOSE_KEY, REAUTH_PURPOSE)
  write(OPERATION_KEY, operation)
}

export function takeReauthState(): {
  operation: ReauthOperation | null
} | null {
  const purpose = read(PURPOSE_KEY)
  const operation = read(OPERATION_KEY)
  clearReauthState()
  if (purpose !== REAUTH_PURPOSE) {
    return null
  }
  return { operation: isReauthOperation(operation) ? operation : null }
}

export function clearReauthState(): void {
  remove(PURPOSE_KEY)
  remove(OPERATION_KEY)
}
