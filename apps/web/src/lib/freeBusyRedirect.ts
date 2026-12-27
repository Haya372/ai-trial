// The whole value must match, not just its prefix: the router would resolve
// a value such as /free-busy/../settings/account to another page (SPEC-015).
const FREE_BUSY_PATH = /^\/free-busy\/[A-Za-z0-9_-]+$/

const KEY = 'sso.redirect'

export function toFreeBusyRedirect(value: unknown): string | undefined {
  return typeof value === 'string' && FREE_BUSY_PATH.test(value)
    ? value
    : undefined
}

// sessionStorage throws when the user blocks site data. Every access swallows
// that: with nothing stored, the SSO login goes to the calendar page as it
// does without a redirect.
function remove(): void {
  try {
    window.sessionStorage.removeItem(KEY)
  } catch {
    // See the comment above.
  }
}

// Removes the path left behind first, so that a path from an SSO login that
// never returned from the IdP is not used by a later, unrelated one.
export function saveSSORedirect(redirect: string | undefined): void {
  remove()
  const path = toFreeBusyRedirect(redirect)
  if (!path) {
    return
  }
  try {
    window.sessionStorage.setItem(KEY, path)
  } catch {
    // See the comment above.
  }
}

export function takeSSORedirect(): string | undefined {
  let value: string | null = null
  try {
    value = window.sessionStorage.getItem(KEY)
  } catch {
    // See the comment above.
  }
  remove()
  return toFreeBusyRedirect(value)
}
