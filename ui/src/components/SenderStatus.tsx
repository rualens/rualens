import clsx from 'clsx'
import { ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { brandLogo } from '../lib/brands'
import { senderState, senderStateLabel, senderStateTone } from '../lib/senders'
import type { Sender } from '../lib/types'
import { Badge } from './ui'

/** SenderStatus is a sender's one status: passing, or the main cause of its failing mail. */
export function SenderStatus({ s }: { s: Sender }) {
  const state = senderState(s)
  return <Badge tone={senderStateTone[state]}>{senderStateLabel(state)}</Badge>
}

/** ApprovedChip marks an approved sender, apart from its status. */
export function ApprovedChip({ partly }: { partly?: boolean }) {
  const { t } = useTranslation()
  return (
    <span className="inline-flex h-5.5 items-center gap-1 rounded-full border border-line-strong px-2 text-xs font-medium whitespace-nowrap text-ink-2">
      <ShieldCheck className="size-3.5" aria-hidden />
      {partly ? t('senders.partlyApproved') : t('senders.approved')}
    </span>
  )
}

/** SenderStatusCell shows the status and, when any of its mail is approved, the approved chip. */
export function SenderStatusCell({ s }: { s: Sender }) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-1.5 sm:justify-start">
      <SenderStatus s={s} />
      {s.approved > 0 && <ApprovedChip partly={!s.is_approved} />}
    </div>
  )
}

/**
 * SenderAvatar shows a known sender's logo, grey until its row is hovered, or the first letter of its
 * name. `color` keeps the logo in color, as in the detail drawer.
 */
export function SenderAvatar({ s, size = 'md', color }: { s: Sender; size?: 'md' | 'lg'; color?: boolean }) {
  const logo = brandLogo(s)
  return (
    <span
      className={clsx(
        'grid shrink-0 place-items-center rounded-md border border-line',
        size === 'lg' ? 'size-10' : 'size-8',
        logo ? 'bg-surface-2' : 'num bg-surface-2 text-xs text-ink-2',
      )}
      aria-hidden
    >
      {logo ? (
        <img
          src={logo.url}
          alt=""
          className={clsx('size-[62%] object-contain', !color && 'brand-logo', logo.mono && 'logo-mono')}
          loading="lazy"
        />
      ) : (
        s.name.charAt(0).toUpperCase()
      )}
    </span>
  )
}
