import { createFileRoute } from '@tanstack/react-router'
import EmailChangeConfirmPage from '../features/account/pages/EmailChangeConfirmPage'

export const Route = createFileRoute('/email-change')({
  component: EmailChangeConfirmPage,
})
