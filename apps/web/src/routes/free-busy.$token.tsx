import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import FreeBusyViewPage from '../features/freebusy/pages/FreeBusyViewPage'

// Outside _authenticated: a logged-out viewer must reach the login page with
// redirect set, which the shared auth guard does not do (SPEC-015).
export const Route = createFileRoute('/free-busy/$token')({
  component: FreeBusyRoute,
})

function FreeBusyRoute() {
  const { token } = Route.useParams()
  const navigate = useNavigate()
  const handleUnauthorized = useCallback(() => {
    // Replace so that going back does not return here only to be sent to the
    // login page again.
    void navigate({
      to: '/login',
      search: { redirect: `/free-busy/${encodeURIComponent(token)}` },
      replace: true,
    })
  }, [navigate, token])
  return <FreeBusyViewPage token={token} onUnauthorized={handleUnauthorized} />
}
