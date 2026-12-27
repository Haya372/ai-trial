import { createFileRoute, useNavigate } from '@tanstack/react-router'
import SignupPage from '../features/auth/pages/SignupPage'
import { toFreeBusyRedirect } from '../lib/freeBusyRedirect'

interface SignupSearch {
  redirect?: string
}

export const Route = createFileRoute('/signup')({
  validateSearch: (search: Record<string, unknown>): SignupSearch =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  component: SignupRoute,
})

function SignupRoute() {
  const navigate = useNavigate()
  const redirect = toFreeBusyRedirect(Route.useSearch().redirect)
  return (
    <SignupPage
      redirect={redirect}
      onSuccess={() =>
        redirect ? navigate({ href: redirect }) : navigate({ to: '/' })
      }
    />
  )
}
