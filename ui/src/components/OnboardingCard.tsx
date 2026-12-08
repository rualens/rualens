import clsx from 'clsx'
import { CircleAlert, CircleCheck, CircleDashed, CircleHelp, type LucideIcon } from 'lucide-react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { fmtDate } from '../lib/format'
import { useDomainOnboarding, useOrg } from '../lib/hooks'
import { onboardingDetail, onboardingFixAt, onboardingStepLabel } from '../lib/onboarding'
import type { OnboardingStep } from '../lib/types'
import { Badge, Card, CardHeader, ErrorBox, Spinner } from './ui'

const statusIcons: Record<OnboardingStep['status'], { icon: LucideIcon; className: string }> = {
  done: { icon: CircleCheck, className: 'text-good-ink' },
  pending: { icon: CircleDashed, className: 'text-ink-3' },
  problem: { icon: CircleAlert, className: 'text-critical-ink' },
  unknown: { icon: CircleHelp, className: 'text-warning-ink' },
}

/**
 * OnboardingCard follows a new domain until its first aggregate report: the DMARC record, where reports go, whether
 * external destinations accept them, the source fetching them, and the report itself, with what to fix.
 */
export function OnboardingCard({ domainId }: { domainId: string }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const q = useDomainOnboarding(domainId)
  const o = q.data
  return (
    <Card>
      <CardHeader
        title={t('onboarding.title')}
        description={t('onboarding.description')}
        actions={
          o &&
          (o.overdue ? (
            <Badge tone="warning">{t('onboarding.overdue', { count: o.wait_days })}</Badge>
          ) : (
            <Badge tone="info">{t('onboarding.waiting')}</Badge>
          ))
        }
      />
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <div className="p-4">
          <ErrorBox error={q.error} />
        </div>
      ) : (
        <ol className="space-y-3 p-4">
          {q.data.steps.map((s) => {
            const { icon: Icon, className } = statusIcons[s.status]
            const detail = s.step === 'first_report' && s.status !== 'done' ? t('onboarding.addedOn', { date: fmtDate(q.data.added_at) }) : onboardingDetail(s, q.data.domain)
            const fixAt = s.status === 'problem' || s.status === 'unknown' ? onboardingFixAt(s.step) : null
            return (
              <li key={s.step} className="flex gap-3">
                <Icon className={clsx('mt-0.5 size-4 shrink-0', className)} aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className={clsx('text-sm font-medium', s.status === 'pending' && 'text-ink-2')}>{onboardingStepLabel(s.step)}</p>
                  {detail && (
                    <p className={clsx('mt-0.5 text-[13px] [overflow-wrap:anywhere]', s.status === 'problem' ? 'text-critical-ink' : 'text-ink-3')}>
                      {detail}
                    </p>
                  )}
                </div>
                {fixAt && (
                  <Link
                    to={fixAt === 'dns' ? `/o/${orgId}/domains/${domainId}?tab=dns` : `/o/${orgId}/sources`}
                    className="shrink-0 text-[13px] underline decoration-line-strong underline-offset-2 hover:decoration-current"
                  >
                    {fixAt === 'dns' ? t('onboarding.openDNS') : t('onboarding.openSources')}
                  </Link>
                )}
              </li>
            )
          })}
        </ol>
      )}
    </Card>
  )
}
