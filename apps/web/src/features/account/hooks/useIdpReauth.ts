import { useEffect, useState } from 'react'
import {
  createSSOAuthorization,
  SSOAuthorizationReauthConflictErrorResponseDetailsItemCode,
  SSOAuthorizationRequestPurpose,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { redirectTo } from '../../../lib/redirect'
import { saveReauthState } from '../../../lib/reauthStorage'
import { SSO_PROVIDER } from '../../../lib/ssoProvider'
import { useAuthStore } from '../../../stores/auth'
import type { ReauthOperation } from '../reauth'

interface IdpReauthCallbacks {
  onPasswordSet: () => void
  onUnauthorized: () => void
}

export function useIdpReauth(
  operation: ReauthOperation,
  { onPasswordSet, onUnauthorized }: IdpReauthCallbacks,
) {
  const clearUser = useAuthStore((s) => s.clearUser)
  const [isRedirecting, setIsRedirecting] = useState(false)
  const [startFailed, setStartFailed] = useState(false)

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
    setStartFailed(false)
    setIsRedirecting(true)
    try {
      const res = await createSSOAuthorization(SSO_PROVIDER, {
        purpose: SSOAuthorizationRequestPurpose.reauth,
      })
      if (res.status === 200) {
        // Saved only after the request is created, so that a failed start
        // leaves no purpose behind (SPEC-014).
        saveReauthState(operation)
        redirectTo(res.data.authorizationUrl)
        return
      }
      if (res.status === 401) {
        // The session is already gone on the server, so the stored user is stale.
        clearUser()
        onUnauthorized()
        return
      }
      setIsRedirecting(false)
      if (
        res.status === 409 &&
        hasDetailCode(
          res.data,
          SSOAuthorizationReauthConflictErrorResponseDetailsItemCode.PASSWORD_SET,
        )
      ) {
        onPasswordSet()
        return
      }
      setStartFailed(true)
    } catch {
      setIsRedirecting(false)
      setStartFailed(true)
    }
  }

  return { start, isRedirecting, startFailed }
}
