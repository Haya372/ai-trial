import { createFileRoute, useNavigate } from '@tanstack/react-router'
import PasswordResetPage from '../../features/auth/pages/PasswordResetPage'

export const Route = createFileRoute('/password-reset/')({
  component: PasswordResetRoute,
})

function PasswordResetRoute() {
  const navigate = useNavigate()
  return (
    <PasswordResetPage
      onSuccess={() => navigate({ to: '/login', replace: true })}
    />
  )
}
