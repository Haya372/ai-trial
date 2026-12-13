import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import SSOCallbackPage from '../../features/auth/pages/SSOCallbackPage'
import type { SSOCallbackDestination } from '../../features/auth/sso'

export const Route = createFileRoute('/sso/callback')({
  component: SSOCallbackRoute,
})

function SSOCallbackRoute() {
  const navigate = useNavigate()
  // Replace so that going back does not return to this one-shot page.
  const onDone = useCallback(
    (destination: SSOCallbackDestination) => {
      switch (destination.to) {
        case 'calendar':
          void navigate({ to: '/', replace: true })
          return
        case 'link':
          void navigate({ to: '/sso/link', replace: true })
          return
        case 'account':
          void navigate({
            to: '/settings/account',
            replace: true,
            state: {
              reauthError: destination.reauthError,
              reauthOperation: destination.reauthOperation,
            },
          })
          return
        case 'login':
          void navigate({
            to: '/login',
            replace: true,
            state: { ssoError: destination.ssoError },
          })
          return
      }
    },
    [navigate],
  )
  return <SSOCallbackPage onDone={onDone} />
}
