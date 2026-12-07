import { createFileRoute, useNavigate } from '@tanstack/react-router'
import SSOLinkPage from '../../features/auth/pages/SSOLinkPage'

export const Route = createFileRoute('/sso/link')({
  component: SSOLinkRoute,
})

function SSOLinkRoute() {
  const navigate = useNavigate()
  // Replace so that going back does not return to a link that is already
  // completed or cancelled.
  return (
    <SSOLinkPage
      onLinked={() => void navigate({ to: '/', replace: true })}
      onCancelled={() => void navigate({ to: '/login', replace: true })}
    />
  )
}
