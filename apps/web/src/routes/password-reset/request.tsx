import { createFileRoute } from '@tanstack/react-router'
import PasswordResetRequestPage from '../../features/auth/pages/PasswordResetRequestPage'

export const Route = createFileRoute('/password-reset/request')({
  component: PasswordResetRequestPage,
})
