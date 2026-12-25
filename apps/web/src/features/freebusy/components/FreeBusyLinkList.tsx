import type { FreeBusyLinkSummary } from '../../../api/generated'
import { getDeviceTimeZone } from '../format'
import FreeBusyLinkListItem from './FreeBusyLinkListItem'

interface FreeBusyLinkListProps {
  links: FreeBusyLinkSummary[]
  onRevoke: (link: FreeBusyLinkSummary) => void
}

export default function FreeBusyLinkList({
  links,
  onRevoke,
}: FreeBusyLinkListProps) {
  const deviceTimeZone = getDeviceTimeZone()
  return (
    <ul className="divide-y rounded-md border px-4">
      {links.map((link) => (
        <FreeBusyLinkListItem
          key={link.id}
          link={link}
          deviceTimeZone={deviceTimeZone}
          onRevoke={onRevoke}
        />
      ))}
    </ul>
  )
}
