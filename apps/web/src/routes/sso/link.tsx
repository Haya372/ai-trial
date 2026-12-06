import { createFileRoute } from '@tanstack/react-router'

// The account link page itself is built in #548.
export const Route = createFileRoute('/sso/link')({
  component: () => null,
})
