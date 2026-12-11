import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import AccountSettingsPage from '../../../features/account/pages/AccountSettingsPage'

export const Route = createFileRoute('/_authenticated/settings/account')({
  component: AccountSettingsRoute,
})

function AccountSettingsRoute() {
  const navigate = useNavigate()
  const handleUnauthorized = useCallback(() => {
    void navigate({ to: '/login' })
  }, [navigate])
  return <AccountSettingsPage onUnauthorized={handleUnauthorized} />
}
