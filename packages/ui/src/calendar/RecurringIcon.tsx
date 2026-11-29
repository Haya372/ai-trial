interface RecurringIconProps {
  // Accessible name. Omit when nearby text already says the event repeats.
  label?: string
}

export function RecurringIcon({ label }: RecurringIconProps) {
  const a11y = label
    ? { role: 'img', 'aria-label': label }
    : { 'aria-hidden': true as const }
  return (
    <svg
      data-slot="calendar-event-recurring-icon"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      className="inline-block size-3 shrink-0 align-[-0.125em]"
      {...a11y}
    >
      <path d="m17 2 4 4-4 4" />
      <path d="M3 11v-1a4 4 0 0 1 4-4h14" />
      <path d="m7 22-4-4 4-4" />
      <path d="M21 13v1a4 4 0 0 1-4 4H3" />
    </svg>
  )
}
