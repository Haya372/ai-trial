import {
  createFileRoute,
  useNavigate,
  useRouterState,
} from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import LoginPage from '../features/auth/pages/LoginPage'
import type { SSOErrorKind } from '../features/auth/sso'

declare module '@tanstack/react-router' {
  interface HistoryState {
    ssoError?: SSOErrorKind
  }
}

export const Route = createFileRoute('/login')({
  component: LoginRoute,
})

function LoginRoute() {
  const navigate = useNavigate()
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
        replace: true,
        state: (prev) => ({ ...prev, ssoError: undefined }),
      })
    }
  }, [navigate, ssoErrorInState])

  return (
    <LoginPage
      initialSSOError={initialSSOError}
      onSuccess={() => navigate({ to: '/' })}
    />
  )
}
