import { useEffect, useState } from 'react'
import { createSSOAuthorization } from '../../../api/generated'
import { saveSSORedirect } from '../../../lib/freeBusyRedirect'
import { clearReauthState } from '../../../lib/reauthStorage'
import { redirectTo } from '../../../lib/redirect'
import { SSO_PROVIDER } from '../../../lib/ssoProvider'
import type { SSOErrorKind } from '../sso'

export function useSSOLogin(initialError?: SSOErrorKind, redirect?: string) {
  const [isRedirecting, setIsRedirecting] = useState(false)
  const [error, setError] = useState<SSOErrorKind | undefined>(initialError)

  useEffect(() => {
    // Going back from the IdP may restore this page from the bfcache with the
    // button still disabled; re-enable it so the user can try again.
    const onPageShow = (event: PageTransitionEvent) => {
      if (event.persisted) {
        setIsRedirecting(false)
      }
    }
    window.addEventListener('pageshow', onPageShow)
    return () => window.removeEventListener('pageshow', onPageShow)
  }, [])

  const start = async () => {
    setError(undefined)
    setIsRedirecting(true)
    // A reauth purpose left behind (going back from the IdP, or a duplicated
    // tab) would make the callback treat this login as a reauthentication
    // (SPEC-014).
    clearReauthState()
    // The callback page reads it to return to the free/busy view (SPEC-015).
    saveSSORedirect(redirect)
    try {
      const res = await createSSOAuthorization(SSO_PROVIDER)
      if (res.status === 200) {
        redirectTo(res.data.authorizationUrl)
        return
      }
      setError(res.status === 429 ? 'startRateLimited' : 'startFailed')
    } catch {
      setError('startFailed')
    }
    setIsRedirecting(false)
  }

  return { start, isRedirecting, error }
}
