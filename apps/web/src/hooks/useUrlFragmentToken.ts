import { useEffect, useState } from 'react'

export function readFragmentToken(hash: string): string | null {
  return new URLSearchParams(hash.slice(1)).get('token') || null
}

export function useUrlFragmentToken(): string | null {
  // Read in the initializer, not the effect: under StrictMode the effect runs
  // twice, and the second run would see the fragment the first one removed.
  const [token] = useState(() => readFragmentToken(window.location.hash))

  useEffect(() => {
    if (readFragmentToken(window.location.hash) === null) return
    // Keep the address bar and browser history free of the token (SPEC-011,
    // SPEC-014). Passing the current state keeps TanStack Router's history
    // entry intact.
    const { pathname, search } = window.location
    window.history.replaceState(window.history.state, '', pathname + search)
  }, [])

  return token
}
