import clsx from 'clsx'
import { ArrowRight } from 'lucide-react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { failingTotal, failureClassDescription, failureClasses, failureClassLabel, failureClassTone } from '../lib/failures'
import { fmtNumber, fmtPercent } from '../lib/format'
import type { FailureClasses } from '../lib/types'
import { Badge, Card, CardHeader } from './ui'

// Each segment takes the color of its legend badge; info and neutral badges are grey.
const barColor = { critical: 'bg-critical', warning: 'bg-warning', notice: 'bg-notice', info: 'bg-ink-3', neutral: 'bg-ink-3', good: 'bg-good' }

/** FailureBreakdown splits the mail failing DMARC by likely cause, linking to the senders behind it. */
export function FailureBreakdown({ failures, sendersLink }: { failures: FailureClasses; sendersLink: string }) {
  const { t } = useTranslation()
  const total = failingTotal(failures)
  return (
    <Card>
      <CardHeader
        title={t('failures.title')}
        description={total ? t('failures.total', { count: total }) : t('failures.none')}
        actions={
          <Link to={sendersLink} className="inline-flex items-center gap-1 text-xs font-medium text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
            {t('nav.senders')} <ArrowRight className="size-3.5" aria-hidden />
          </Link>
        }
      />
      {total > 0 && (
        <div className="space-y-4 p-4">
          <div className="flex h-2.5 gap-1" aria-hidden>
            {failureClasses.map(
              (c) =>
                failures[c] > 0 && (
                  <div
                    key={c}
                    className={clsx('h-full min-w-1 rounded-full', barColor[failureClassTone[c]])}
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
                    <Badge tone={failureClassTone[c]}>{failureClassLabel(c)}</Badge>
                  </dt>
                  <p className="mt-1 text-xs text-ink-3">{failureClassDescription(c)}</p>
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
