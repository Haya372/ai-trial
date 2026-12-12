import { Text } from '@repo/ui'
import type { ReactNode } from 'react'

interface AccountSectionProps {
  title: string
  children: ReactNode
}

export default function AccountSection({
  title,
  children,
}: AccountSectionProps) {
  return (
    // Text does not take an id for aria-labelledby, so the region is named directly.
    <section aria-label={title} className="flex flex-col items-start gap-2">
      <Text variant="h2">{title}</Text>
      {children}
    </section>
  )
}
