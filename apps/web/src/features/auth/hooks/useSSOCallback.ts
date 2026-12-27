import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { completeSSOAuthorization, getMe } from '../../../api/generated'
import { takeSSORedirect } from '../../../lib/freeBusyRedirect'
import { takeReauthState } from '../../../lib/reauthStorage'
import { SSO_PROVIDER } from '../../../lib/ssoProvider'
import { useAuthStore } from '../../../stores/auth'
import {
  readSSOCallbackParams,
  type SSOCallbackDestination,
  type SSOCallbackParams,
  toSSOCallbackOutcome,
  toSSOReauthCallbackOutcome,
} from '../sso'

const failed: SSOCallbackDestination = { to: 'login', ssoError: 'failed' }

export function useSSOCallback(
  onDone: (destination: SSOCallbackDestination) => void,
) {
  const queryClient = useQueryClient()
  const setUser = useAuthStore((s) => s.setUser)
  // StrictMode runs the effect twice on the same instance; the code is
  // one-shot, so it must be sent only once per page view.
  const startedRef = useRef(false)

  useEffect(() => {
    if (startedRef.current) {
      return
    }
    startedRef.current = true
    const params = readSSOCallbackParams(window.location.search)
    // Remove the code and state so that reloading or going back to this page
    // does not resend them (SPEC-012).
    window.history.replaceState(
      window.history.state,
      '',
      window.location.pathname,
    )

    // Taken before any early return so that every outcome, including
    // a cancel or an error, leaves no purpose or operation behind (SPEC-014).
    const reauth = takeReauthState()
    // Taken and removed for every outcome as well (SPEC-015). A
    // reauthentication started from the account settings page, so a path
    // left behind by an earlier login is not its destination.
    const savedRedirect = takeSSORedirect()
    const redirect = reauth ? undefined : savedRedirect
    const reauthFailed: SSOCallbackDestination = {
      to: 'account',
      reauthError: 'failed',
    }

    const finish = async (
      p: SSOCallbackParams,
    ): Promise<SSOCallbackDestination> => {
      switch (p.kind) {
        case 'none':
          return reauth ? { to: 'account' } : { to: 'login' }
        case 'error':
          if (p.error === 'access_denied') {
            return reauth ? { to: 'account' } : { to: 'login' }
          }
          return reauth ? reauthFailed : failed
        case 'code':
          break
      }
      let res: Awaited<ReturnType<typeof completeSSOAuthorization>>
      try {
        res = await completeSSOAuthorization(SSO_PROVIDER, {
          code: p.code,
          state: p.state,
        })
      } catch {
        return reauth ? reauthFailed : failed
      }
      const outcome = reauth
        ? toSSOReauthCallbackOutcome(res)
        : toSSOCallbackOutcome(res)
      switch (outcome.kind) {
        case 'link':
          return { to: 'link' }
        case 'login':
          return outcome.ssoError
            ? { to: 'login', ssoError: outcome.ssoError }
            : { to: 'login' }
        case 'account':
          return { to: 'account', reauthError: outcome.reauthError }
        case 'reauthenticated':
          return reauth?.operation
            ? { to: 'account', reauthOperation: reauth.operation }
            : { to: 'account' }
        case 'session':
          try {
            // The callback response has no user, but the authenticated routes
            // read the user from the store.
            const me = await getMe()
            if (me.status !== 200) {
              return failed
            }
            // Same as password login: drop queries fetched while logged out.
            queryClient.clear()
            setUser(me.data)
            return { to: 'calendar' }
          } catch {
            return failed
          }
      }
    }

    const withRedirect = (
      destination: SSOCallbackDestination,
    ): SSOCallbackDestination =>
      redirect && (destination.to === 'calendar' || destination.to === 'login')
        ? { ...destination, redirect }
        : destination

    void finish(params).then(withRedirect).then(onDone)
  }, [onDone, queryClient, setUser])
}
