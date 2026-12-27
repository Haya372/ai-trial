import {
  createFileRoute,
  useNavigate,
  useRouterState,
} from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import type { LoginNoticeKind } from '../features/auth/components/LoginNoticeAlert'
import LoginPage from '../features/auth/pages/LoginPage'
import type { SSOErrorKind } from '../features/auth/sso'
import { toFreeBusyRedirect } from '../lib/freeBusyRedirect'

declare module '@tanstack/react-router' {
  interface HistoryState {
    ssoError?: SSOErrorKind
    loginNotice?: LoginNoticeKind
  }
}

interface LoginSearch {
  redirect?: string
}

export const Route = createFileRoute('/login')({
  validateSearch: (search: Record<string, unknown>): LoginSearch =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  component: LoginRoute,
})

function LoginRoute() {
  const navigate = useNavigate()
  const redirect = toFreeBusyRedirect(Route.useSearch().redirect)
  const ssoErrorInState = useRouterState({
    select: (s) => s.location.state.ssoError,
  })
  const loginNoticeInState = useRouterState({
    select: (s) => s.location.state.loginNotice,
  })
  const [initialSSOError] = useState(ssoErrorInState)
  const [initialNotice] = useState(loginNoticeInState)

  useEffect(() => {
    // history.state survives a reload; clear both transient values in one
    // navigate call so the messages appear only right after the redirect.
    if (ssoErrorInState || loginNoticeInState) {
      void navigate({
        to: '/login',
        search: (prev) => prev,
        replace: true,
        state: (prev) => ({
          ...prev,
          ssoError: undefined,
          loginNotice: undefined,
        }),
      })
    }
  }, [navigate, ssoErrorInState, loginNoticeInState])

  return (
    <LoginPage
      initialSSOError={initialSSOError}
      initialNotice={initialNotice}
      redirect={redirect}
      onSuccess={() =>
        void (redirect ? navigate({ href: redirect }) : navigate({ to: '/' }))
      }
      onTwoFactorRequired={() =>
        // Push so the user can go back to the login screen with the browser
        // back button.
        void navigate({
          to: '/login/two-factor',
          search: redirect ? { redirect } : {},
        })
      }
    />
  )
}
