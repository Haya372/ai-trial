import { useState } from 'react'

/**
 * Counts how many times `open` has turned true. Used as the key of a dialog's
 * content: Base UI keeps the popup mounted until the exit animation ends, so
 * the content stays as it was while it fades out, and a reopen (even during
 * the fade) mounts it afresh.
 */
export function useOpenGeneration(open: boolean): number {
  const [generation, setGeneration] = useState(0)
  const [prevOpen, setPrevOpen] = useState(open)
  // Adjusted during render rather than in an effect, so that the first render
  // after reopening already uses the new key.
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) setGeneration((g) => g + 1)
  }
  return generation
}
