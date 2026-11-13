import clsx from 'clsx'

import { severityTone } from '../lib/format'
import type { DNSFinding } from '../lib/types'
import { Badge } from './ui'

/** Findings lists the findings of a DNS check, each with its severity. */
export function Findings({ findings, className }: { findings: DNSFinding[]; className?: string }) {
  if (findings.length === 0) return null
  return (
    <ul className={clsx('space-y-1.5', className)}>
      {findings.map((f) => (
        <li key={f.message} className="flex items-start gap-2 text-sm">
          <Badge tone={severityTone[f.severity]}>{f.severity}</Badge>
          <span className="text-ink-2">{f.message}</span>
        </li>
      ))}
    </ul>
  )
}
