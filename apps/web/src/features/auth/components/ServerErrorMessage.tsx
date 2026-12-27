import type { ReactNode } from 'react'

interface ServerErrorMessageProps {
  children: ReactNode
}

export function ServerErrorMessage({ children }: ServerErrorMessageProps) {
  return (
    <span className="text-destructive text-sm block min-h-5">{children}</span>
  )
}
