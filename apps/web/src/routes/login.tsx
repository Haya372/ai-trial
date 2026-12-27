import {
  createFileRoute,
  useNavigate,
  useRouterState,
} from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import type { LoginNoticeKind } from '../features/auth/components/LoginNoticeAlert'
import LoginPage from '../features/auth/pages/LoginPage'
import type { SSOErrorKind } from '../features/auth/sso'

declare module '@tanstack/react-router' {
  interface HistoryState {
    ssoError?: SSOErrorKind
    loginNotice?: LoginNoticeKind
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
      onSuccess={() => void navigate({ to: '/' })}
      onTwoFactorRequired={() =>
        // Push so the user can go back to the login screen with the browser
        // back button.
        void navigate({ to: '/login/two-factor' })
      }
    />
  )
}
