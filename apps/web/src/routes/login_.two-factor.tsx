import { createFileRoute, useNavigate } from '@tanstack/react-router'
import TwoFactorLoginPage from '../features/auth/pages/TwoFactorLoginPage'
import type { LoginNoticeKind } from '../features/auth/components/LoginNoticeAlert'

export const Route = createFileRoute('/login_/two-factor')({
  component: TwoFactorLoginRoute,
})

function TwoFactorLoginRoute() {
  const navigate = useNavigate()
  return (
    <TwoFactorLoginPage
      onSuccess={() =>
        // Replace history so back button does not return to the used entry page.
        void navigate({ to: '/', replace: true })
      }
      onExpired={() =>
        void navigate({
          to: '/login',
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
