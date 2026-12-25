import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import FreeBusyLinksPage from '../../features/freebusy/pages/FreeBusyLinksPage'

export const Route = createFileRoute('/_authenticated/free-busy-links')({
  component: FreeBusyLinksRoute,
})

function FreeBusyLinksRoute() {
  const navigate = useNavigate()
  const handleUnauthorized = useCallback(() => {
    // Replace so that going back does not return to this page, which the
    // auth guard would send straight back to the login page.
    void navigate({ to: '/login', replace: true })
  }, [navigate])
  return <FreeBusyLinksPage onUnauthorized={handleUnauthorized} />
}
