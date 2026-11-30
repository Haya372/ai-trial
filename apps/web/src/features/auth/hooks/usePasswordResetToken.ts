import { useEffect, useState } from 'react'
import { readPasswordResetToken } from '../utils'

export function usePasswordResetToken(): string | null {
  // Read in the initializer, not the effect: under StrictMode the effect runs
  // twice, and the second run would see the fragment the first one removed.
  const [token] = useState(() => readPasswordResetToken(window.location.hash))

  useEffect(() => {
    if (readPasswordResetToken(window.location.hash) === null) return
    // Keep the address bar and browser history free of the token (SPEC-011).
    // Passing the current state keeps TanStack Router's history entry intact.
    const { pathname, search } = window.location
    window.history.replaceState(window.history.state, '', pathname + search)
  }, [])

  return token
}
