import clsx from 'clsx'

import { severityTone } from '../lib/format'
import type { DNSFinding } from '../lib/types'
import { SuggestedRecord } from './CopyButton'
import { Badge } from './ui'

/**
 * Findings lists the findings of a DNS check, each with its severity, then the corrected records they suggest.
 * Findings fixed by the same record share it, so each record is shown once.
 */
export function Findings({ findings, name, className }: { findings: DNSFinding[]; name?: string; className?: string }) {
  if (findings.length === 0) return null
  const fixes = [...new Set(findings.flatMap((f) => (f.fix ? [f.fix] : [])))]
  return (
    <div className={clsx('space-y-2', className)}>
      <ul className="space-y-1.5">
        {findings.map((f) => (
          <li key={f.message} className="flex items-start gap-2 text-sm">
            <Badge tone={severityTone[f.severity]}>{f.severity}</Badge>
            <span className="text-ink-2">{f.message}</span>
          </li>
        ))}
      </ul>
      {fixes.map((fix) => (
        <SuggestedRecord key={fix} name={name} value={fix} />
      ))}
    </div>
  )
}
