import clsx from 'clsx'
import { useTranslation } from 'react-i18next'

import { findingMessage } from '../lib/findings'
import { severityTone } from '../lib/format'
import { msg } from '../lib/i18n'
import { authorizationCode, isReportAddressFinding } from '../lib/reportAddress'
import type { DNSFinding } from '../lib/types'
import { SuggestedRecord } from './CopyButton'
import { ApplyFix } from './DNSFix'
import { ReportAddressFix } from './ReportAddressFix'
import { Badge } from './ui'

const severityLabel = {
  error: msg('findings.severity.error'),
  warning: msg('findings.severity.warning'),
  info: msg('findings.severity.info'),
}

/**
 * Findings lists the findings of a DNS check, each with its severity, then the corrected records they suggest.
 * Findings fixed by the same record share it, so each record is shown once.
 */
export function Findings({ findings: all, name, className }: { findings: DNSFinding[]; name?: string; className?: string }) {
  const { t } = useTranslation()
  // A DMARC record that should send reports gets an address field, which suggests the record and its authorization.
  const addressFinding = all.find(isReportAddressFinding)
  const findings = addressFinding ? all.filter((f) => f.code !== authorizationCode) : all
  if (findings.length === 0) return null
  // One suggestion per change: findings fixed by the same record share it.
  const fixes = [
    ...new Map(
      findings.flatMap((f) =>
        f.fix && f !== addressFinding ? [[`${f.fix_name ?? name}\n${f.fix_old ?? ''}\n${f.fix}`, f] as const] : [],
      ),
    ).values(),
  ]
  return (
    <div className={clsx('space-y-2', className)}>
      <ul className="space-y-1.5">
        {findings.map((f) => (
          <li key={f.message} className="flex items-start gap-2 text-sm">
            <Badge tone={severityTone[f.severity]}>{t(severityLabel[f.severity])}</Badge>
            <span className="text-ink-2">{findingMessage(f)}</span>
          </li>
        ))}
      </ul>
      {addressFinding && <ReportAddressFix finding={addressFinding} />}
      {fixes.map((f) => (
        <SuggestedRecord
          key={`${f.fix_name}\n${f.fix_old}\n${f.fix}`}
          name={f.fix_name ?? name}
          type={f.fix_type}
          value={f.fix!}
          actions={f.fix_name && !f.fix_type && <ApplyFix name={f.fix_name} old={f.fix_old ?? ''} value={f.fix!} />}
        />
      ))}
    </div>
  )
}
