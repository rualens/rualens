import { useQuery } from '@tanstack/react-query'
import { ArrowRight, Info } from 'lucide-react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { api, qs } from '../lib/api'
import { daysAgo, fmtCompact, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { tlsResultLabel, tlsSetupHint, tlsTone } from '../lib/tls'
import type { MTASTSCheck, Source, TLSStats } from '../lib/types'
import { Badge, Card, CardHeader, ErrorBox, Spinner } from './ui'

/** TLSCard sums up a domain's TLS reports of the last 30 days and says when they cannot reach RuaLens. */
export function TLSCard({ domainId, domain, check }: { domainId: string; domain: string; check: MTASTSCheck | null }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const q = qs({ from: daysAgo(29), to: daysAgo(0), domain_id: domainId })
  const stats = useQuery({
    queryKey: ['stats-tls', orgId, q],
    queryFn: () => api.get<TLSStats>(`${base}/stats/tls${q}`),
  })
  const sources = useQuery({ queryKey: ['sources', orgId], queryFn: () => api.get<Source[]>(`${base}/sources`) })
  const s = stats.data
  const sessions = s ? s.successful + s.failed : 0
  const hint = sources.data ? tlsSetupHint(domain, check, sources.data) : null
  return (
    <Card>
      <CardHeader
        title={t('nav.tls')}
        description={t('tlsCard.description')}
        actions={
          <Link
            to={`/o/${orgId}/tls?domain=${domainId}`}
            className="inline-flex items-center gap-1 text-xs text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
          >
            {t('tlsCard.all')} <ArrowRight className="size-3.5" aria-hidden />
          </Link>
        }
      />
      {stats.isPending ? (
        <Spinner />
      ) : stats.error ? (
        <div className="p-4">
          <ErrorBox error={stats.error} />
        </div>
      ) : (
        <div className="space-y-4 p-4">
          {sessions > 0 ? (
            <>
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <span className="tabular text-2xl font-semibold tracking-tight">{fmtPercent(s!.successful, sessions)}</span>
                <span className="text-sm text-ink-2">{t('tlsCard.ofSessions', { count: sessions, sessions: fmtCompact(sessions) })}</span>
              </div>
              {s!.by_result.length > 0 ? (
                <ul className="space-y-1.5 text-sm">
                  {s!.by_result.slice(0, 4).map((r) => (
                    <li key={r.key} className="flex items-center justify-between gap-3">
                      <Badge tone={tlsTone(s!.successful, s!.failed)}>{tlsResultLabel(r.key)}</Badge>
                      <span className="tabular text-ink-2">{fmtCompact(r.sessions)}</span>
                    </li>
                  ))}
                </ul>
              ) : (
                <Badge tone="good">{t('tlsCard.noFailures')}</Badge>
              )}
            </>
          ) : (
            <p className="text-sm text-ink-2">{t('tlsCard.none')}</p>
          )}
          {hint && (
            <p className="flex items-start gap-2 rounded-md border border-line bg-surface-2 p-3 text-xs text-ink-2">
              <Info className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
              <span className="break-words">{hint}</span>
            </p>
          )}
        </div>
      )}
    </Card>
  )
}
