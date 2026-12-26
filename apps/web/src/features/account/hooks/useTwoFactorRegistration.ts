import { useEffect, useEffectEvent, useRef, useState } from 'react'
import {
  startTwoFactorRegistration,
  TwoFactorRegistrationConflictErrorResponseDetailsItemCode,
} from '../../../api/generated'
import { hasDetailCode } from '../../../lib/errorMessage'
import { useAuthStore } from '../../../stores/auth'
import { isReauthRequired } from '../reauth'

export type RegistrationState =
  | { status: 'starting' }
  | { status: 'ready'; secret: string; otpauthUri: string }
  | { status: 'failed' }

interface UseTwoFactorRegistrationCallbacks {
  onReauthRequired: () => void
  onAlreadyEnabled: () => void
  onPasswordRequired: () => void
  onAccountStale: () => void
  onUnauthorized: () => void
}

export function useTwoFactorRegistration({
  onReauthRequired,
  onAlreadyEnabled,
  onPasswordRequired,
  onAccountStale,
  onUnauthorized,
}: UseTwoFactorRegistrationCallbacks) {
  const clearUser = useAuthStore((s) => s.clearUser)
  const [state, setState] = useState<RegistrationState>({
    status: 'starting',
  })
  // A response that arrives after the dialog closed must not reopen the
  // reauth dialog or show a toast for a dialog the user already left.
  const mountedRef = useRef(true)

  const start = async () => {
    setState({ status: 'starting' })
    let res: Awaited<ReturnType<typeof startTwoFactorRegistration>>
    try {
      res = await startTwoFactorRegistration()
    } catch {
      if (mountedRef.current) setState({ status: 'failed' })
      return
    }
    if (!mountedRef.current) return
    if (res.status === 401) {
      clearUser()
      onUnauthorized()
      return
    }
    if (isReauthRequired(res)) {
      // The caller refetches the account as part of reopening the reauth
      // dialog.
      onReauthRequired()
      return
    }
    // SPEC-014: refetch after every response, since another tab may have
    // changed the account.
    onAccountStale()
    if (res.status === 200) {
      setState({ status: 'ready', ...res.data })
      return
    }
    if (res.status === 409) {
      const code = TwoFactorRegistrationConflictErrorResponseDetailsItemCode
      if (hasDetailCode(res.data, code.TWO_FACTOR_ALREADY_ENABLED)) {
        onAlreadyEnabled()
        return
      }
      if (hasDetailCode(res.data, code.PASSWORD_REQUIRED)) {
        onPasswordRequired()
        return
      }
    }
    setState({ status: 'failed' })
  }
  const startOnMount = useEffectEvent(() => void start())

  // StrictMode runs the mount effect twice. A second start would replace the
  // pending registration on the server, and whichever response arrives last
  // could show a secret that no longer exists.
  const startedRef = useRef(false)

  useEffect(() => {
    mountedRef.current = true
    if (!startedRef.current) {
      startedRef.current = true
      startOnMount()
    }
    return () => {
      mountedRef.current = false
    }
  }, [])

  return { state, start }
}
