import clsx from 'clsx'
import { ArrowRight } from 'lucide-react'
import { Link } from 'react-router'

import { failingTotal, failureClassDescription, failureClasses, failureClassLabel, failureClassTone } from '../lib/failures'
import { fmtNumber, fmtPercent } from '../lib/format'
import type { FailureClasses } from '../lib/types'
import { Badge, Card, CardHeader } from './ui'

const barColor = { critical: 'bg-critical', warning: 'bg-warning', info: 'bg-series-1', neutral: 'bg-ink-3', good: 'bg-good' }

/** FailureBreakdown splits the mail failing DMARC by likely cause, linking to the senders behind it. */
export function FailureBreakdown({ failures, sendersLink }: { failures: FailureClasses; sendersLink: string }) {
  const total = failingTotal(failures)
  return (
    <Card>
      <CardHeader
        title="Failing mail by cause"
        description={total ? `${fmtNumber(total)} messages failed DMARC in this period` : 'No mail failed DMARC in this period'}
        actions={
          <Link to={sendersLink} className="inline-flex items-center gap-1 text-xs font-medium text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
            Senders <ArrowRight className="size-3.5" aria-hidden />
          </Link>
        }
      />
      {total > 0 && (
        <div className="space-y-4 p-4">
          <div className="flex h-2.5 overflow-hidden rounded-full bg-surface-2" aria-hidden>
            {failureClasses.map(
              (c) =>
                failures[c] > 0 && (
                  <div
                    key={c}
                    className={clsx('h-full', barColor[failureClassTone[c]])}
                    style={{ width: `${(failures[c] / total) * 100}%` }}
                  />
                ),
            )}
          </div>
          <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
            {failureClasses.map((c) => (
              <div key={c} className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <dt>
                    <Badge tone={failureClassTone[c]}>{failureClassLabel[c]}</Badge>
                  </dt>
                  <p className="mt-1 text-xs text-ink-3">{failureClassDescription[c]}</p>
                </div>
                <dd className="text-right">
                  <div className="tabular text-sm font-semibold">{fmtNumber(failures[c])}</div>
                  <div className="tabular text-xs text-ink-3">{fmtPercent(failures[c], total)}</div>
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </Card>
  )
}
