import clsx from 'clsx'
import {
  Bell,
  FileDiff,
  Inbox,
  KeyRound,
  KeySquare,
  LockKeyholeOpen,
  MailClock,
  MailX,
  Rocket,
  ShieldAlert,
  TrendingDown,
  type LucideIcon,
} from 'lucide-react'

import { alertSeverity } from '../lib/alerts'
import type { Alert } from '../lib/types'

const typeIcons: Record<string, LucideIcon> = {
  new_failing_sender: ShieldAlert,
  pass_rate_drop: TrendingDown,
  missing_reports: MailX,
  source_failure: Inbox,
  dns_change: FileDiff,
  rollout_ready: Rocket,
  tls_failures: LockKeyholeOpen,
  first_report_missing: MailClock,
  dkim_rotation: KeyRound,
  token_expiry: KeySquare,
}

/** AlertIcon shows an alert's type, colored by its severity while it is open. */
export function AlertIcon({ a }: { a: Alert }) {
  const Icon = typeIcons[a.type] ?? Bell
  const tone = a.state === 'open' ? (alertSeverity[a.type] ?? 'info') : 'neutral'
  return (
    <span
      className={clsx(
        'grid size-8 shrink-0 place-items-center rounded-md',
        tone === 'critical' && 'bg-critical-soft text-critical-ink',
        tone === 'warning' && 'bg-warning-soft text-warning-ink',
        (tone === 'info' || tone === 'neutral') && 'bg-surface-2 text-ink-2',
      )}
    >
      <Icon className="size-4" aria-hidden />
    </span>
  )
}
