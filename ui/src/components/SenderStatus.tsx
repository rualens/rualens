import { failingTotal, failureClassLabel, topFailureClass } from '../lib/failures'
import { senderConcerning } from '../lib/senders'
import type { Sender } from '../lib/types'
import { Badge } from './ui'

/** SenderStatus tells whether a sender is approved, and whether its unapproved mail fails. */
export function SenderStatus({ s }: { s: Sender }) {
  if (s.is_approved) return <Badge tone="good">Approved</Badge>
  if (senderConcerning(s) > 0) return <Badge tone="critical">Unapproved, failing</Badge>
  if (s.approved > 0) return <Badge tone="info">Partly approved</Badge>
  return <Badge tone="neutral">Unapproved</Badge>
}

/** SenderStatusCell adds the main cause of a sender's failing mail below its status. */
export function SenderStatusCell({ s }: { s: Sender }) {
  const top = topFailureClass(s.failures)
  return (
    <div className="flex flex-col items-end gap-1 sm:items-start">
      <SenderStatus s={s} />
      {top && (
        <span className="text-xs text-ink-3">
          {failingTotal(s.failures) > s.failures[top] ? `Mostly ${failureClassLabel[top].toLowerCase()}` : failureClassLabel[top]}
        </span>
      )}
    </div>
  )
}

/** SenderAvatar is the first letter of a sender's name in a small tile. */
export function SenderAvatar({ name }: { name: string }) {
  return (
    <span
      className="num grid size-8 shrink-0 place-items-center rounded-md border border-line bg-surface-2 text-xs text-ink-2"
      aria-hidden
    >
      {name.charAt(0).toUpperCase()}
    </span>
  )
}
