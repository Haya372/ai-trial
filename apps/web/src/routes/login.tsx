import {
  createFileRoute,
  useNavigate,
  useRouterState,
} from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import LoginPage from '../features/auth/pages/LoginPage'
import type { SSOErrorKind } from '../features/auth/sso'
import { toFreeBusyRedirect } from '../lib/freeBusyRedirect'

declare module '@tanstack/react-router' {
  interface HistoryState {
    ssoError?: SSOErrorKind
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
  const [initialSSOError] = useState(ssoErrorInState)

  useEffect(() => {
    // history.state survives a reload; clear it so the SSO error is shown
    // only right after the redirect (SPEC-012).
    if (ssoErrorInState) {
      void navigate({
        to: '/login',
        search: (prev) => prev,
        replace: true,
        state: (prev) => ({ ...prev, ssoError: undefined }),
      })
    }
  }, [navigate, ssoErrorInState])

  return (
    <LoginPage
      initialSSOError={initialSSOError}
      redirect={redirect}
      onSuccess={() =>
        redirect ? navigate({ href: redirect }) : navigate({ to: '/' })
      }
    />
  )
}
