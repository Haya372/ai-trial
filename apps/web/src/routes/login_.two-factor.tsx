import { createFileRoute, useNavigate } from '@tanstack/react-router'
import TwoFactorLoginPage from '../features/auth/pages/TwoFactorLoginPage'
import type { LoginNoticeKind } from '../features/auth/components/LoginNoticeAlert'
import { toFreeBusyRedirect } from '../lib/freeBusyRedirect'

interface TwoFactorLoginSearch {
  redirect?: string
}

export const Route = createFileRoute('/login_/two-factor')({
  validateSearch: (search: Record<string, unknown>): TwoFactorLoginSearch =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  component: TwoFactorLoginRoute,
})

function TwoFactorLoginRoute() {
  const navigate = useNavigate()
  const redirect = toFreeBusyRedirect(Route.useSearch().redirect)
  return (
    <TwoFactorLoginPage
      redirect={redirect}
      onSuccess={() =>
        // Replace history so back button does not return to the used entry page.
        void (redirect
          ? navigate({ href: redirect, replace: true })
          : navigate({ to: '/', replace: true }))
      }
      onExpired={() =>
        void navigate({
          to: '/login',
          search: redirect ? { redirect } : {},
          replace: true,
          state: (prev) => ({
            ...prev,
            loginNotice: 'twoFactorExpired' as LoginNoticeKind,
          }),
        })
      }
    />
  )
}
