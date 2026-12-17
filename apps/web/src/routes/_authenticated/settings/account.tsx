import {
  createFileRoute,
  useNavigate,
  useRouterState,
} from '@tanstack/react-router'
import { useCallback, useEffect, useState } from 'react'
import AccountSettingsPage from '../../../features/account/pages/AccountSettingsPage'
import type {
  ReauthCallbackError,
  ReauthOperation,
} from '../../../features/account/reauth'

declare module '@tanstack/react-router' {
  interface HistoryState {
    reauthError?: ReauthCallbackError
    reauthOperation?: ReauthOperation
  }
}

export const Route = createFileRoute('/_authenticated/settings/account')({
  component: AccountSettingsRoute,
})

function AccountSettingsRoute() {
  const navigate = useNavigate()
  const reauthErrorInState = useRouterState({
    select: (s) => s.location.state.reauthError,
  })
  const reauthOperationInState = useRouterState({
    select: (s) => s.location.state.reauthOperation,
  })
  const [initialReauthError] = useState(reauthErrorInState)
  const [initialOperation] = useState(reauthOperationInState)

  useEffect(() => {
    // history.state survives a reload; clear it so that the message and the
    // operation's dialog appear only right after returning from the IdP. The
    // values are captured in useState first, so the page keeps them after the
    // state is cleared.
    if (reauthErrorInState || reauthOperationInState) {
      void navigate({
        to: '/settings/account',
        replace: true,
        state: (prev) => ({
          ...prev,
          reauthError: undefined,
          reauthOperation: undefined,
        }),
      })
    }
  }, [navigate, reauthErrorInState, reauthOperationInState])

  const handleUnauthorized = useCallback(() => {
    // Replace so that going back does not return to this page, which the
    // auth guard would send straight back to the login page.
    void navigate({ to: '/login', replace: true })
  }, [navigate])
  return (
    <AccountSettingsPage
      onUnauthorized={handleUnauthorized}
      initialReauthError={initialReauthError}
      initialOperation={initialOperation}
    />
  )
}
