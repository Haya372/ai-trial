import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import AccountSettingsPage from '../../../features/account/pages/AccountSettingsPage'

export const Route = createFileRoute('/_authenticated/settings/account')({
  component: AccountSettingsRoute,
})

function AccountSettingsRoute() {
  const navigate = useNavigate()
  const handleUnauthorized = useCallback(() => {
    // Replace so that going back does not return to this page, which the
    // auth guard would send straight back to the login page.
    void navigate({ to: '/login', replace: true })
  }, [navigate])
  return <AccountSettingsPage onUnauthorized={handleUnauthorized} />
}
