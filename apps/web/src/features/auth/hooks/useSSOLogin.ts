import { useEffect, useState } from 'react'
import { createSSOAuthorization } from '../../../api/generated'
import { redirectTo } from '../../../lib/redirect'
import { SSO_PROVIDER } from '../../../lib/ssoProvider'
import type { SSOErrorKind } from '../sso'

export function useSSOLogin(initialError?: SSOErrorKind) {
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
