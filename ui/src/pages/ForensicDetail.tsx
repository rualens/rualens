import { useQuery } from '@tanstack/react-query'
import { ChevronDown, EyeOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'

import { Badge, Card, CardHeader, DescItem, ErrorBox, PageHeader, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { authFailureLabel, delivery, verdict as verdictOf } from '../lib/forensic'
import { fmtDateTime } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { ForensicAuth, ForensicDetail } from '../lib/types'

export default function ForensicDetailPage() {
  const { t } = useTranslation()
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const report = useQuery({
    queryKey: ['forensic-report', orgId, reportId],
    queryFn: () => api.get<ForensicDetail>(`${base}/forensic/${reportId}`),
  })
  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const title = r.original_subject || (r.redacted ? t('forensic.detail.untitled') : t('forensic.detail.noSubject'))
  const verdict = verdictOf(r.verdict)
  const outcome = delivery(r.delivery_result)
  const reporter = r.reporter || t('forensic.detail.unknownReceiver')
  const sent = r.original_from
    ? t('forensic.detail.fromReportedBy', { from: r.original_from, reporter })
    : t('forensic.detail.reportedBy', { reporter })
  const summary = r.arrival_date ? t('forensic.detail.withArrival', { summary: sent, arrival: fmtDateTime(r.arrival_date) }) : sent
  const headerLines = r.original_headers ? r.original_headers.split('\n').filter((l) => /^\S[^:]*:/.test(l)).length : 0

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: t('nav.failure'), to: `/o/${orgId}/forensic` }, { label: title }]}
        title={title}
        description={summary}
      />
      <div className="space-y-4">
        {r.redacted && (
          <p className="flex items-start gap-2 rounded-lg bg-surface px-5 py-3 text-sm text-ink-2">
            <EyeOff className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
            {t('forensic.detail.redacted')}
          </p>
        )}
        <div className="grid gap-3 md:grid-cols-3">
          <Cell label={t('forensic.list.verdict')} badge={<Badge tone={verdict.tone}>{verdict.label}</Badge>}>
            {verdict.help}
          </Cell>
          <Cell label={t('forensic.list.delivery')} badge={<Badge tone={outcome.tone}>{outcome.label}</Badge>}>
            {outcome.help}
          </Cell>
          <Cell
            label={t('forensic.detail.source')}
            badge={r.asn ? <span className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs text-ink-2">AS{r.asn}</span> : null}
          >
            <span className="block font-mono text-xs text-ink [overflow-wrap:anywhere]">{r.source_ip ?? t('forensic.detail.notReported')}</span>
            {r.ptr && <span className="block [overflow-wrap:anywhere]">{r.ptr}</span>}
            {(r.as_org || r.country) && <span className="block">{[r.as_org, r.country].filter(Boolean).join(' · ')}</span>}
          </Cell>
        </div>
        <div className="grid gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader title={t('forensic.detail.message')} />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm [overflow-wrap:anywhere]">
              <DescItem label={t('forensic.detail.headerFrom')}>
                <Masked on={r.redacted}>{r.original_from || '–'}</Masked>
              </DescItem>
              <DescItem label={t('forensic.detail.envelopeFrom')}>
                <Masked on={r.redacted}>{r.original_mail_from || '–'}</Masked>
              </DescItem>
              <DescItem label={t('forensic.detail.envelopeTo')}>
                <Masked on={r.redacted}>{r.original_rcpt_to || '–'}</Masked>
              </DescItem>
              <DescItem label={t('forensic.detail.subject')}>
                {r.redacted ? <span className="text-ink-3">{t('forensic.detail.removed')}</span> : r.original_subject || '–'}
              </DescItem>
              <DescItem label={t('forensic.list.domain')}>{r.domain || '–'}</DescItem>
              <DescItem label={t('forensic.list.arrival')}>
                <span className="num">{fmtDateTime(r.arrival_date)}</span>
              </DescItem>
            </dl>
          </Card>
          <Card>
            <CardHeader title={t('forensic.list.failure')} />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm [overflow-wrap:anywhere]">
              <DescItem label={t('forensic.detail.feedbackType')}>{r.feedback_type || '–'}</DescItem>
              <DescItem label={t('forensic.detail.authFailure')}>
                {r.auth_failure
                  .split(/[\s,]+/)
                  .filter(Boolean)
                  .map(authFailureLabel)
                  .join(', ') || '–'}
              </DescItem>
              <DescItem label={t('forensic.detail.identityAlignment')}>{r.identity_alignment || '–'}</DescItem>
              <DescItem label={t('forensic.authFailure.dkim')}>
                <Results results={r.dkim} fallback={r.dkim_domain ? `${r.dkim_domain}${r.dkim_selector ? ` (${r.dkim_selector})` : ''}` : ''} />
              </DescItem>
              <DescItem label={t('forensic.authFailure.spf')}>
                <Results results={r.spf} fallback={r.spf_dns} />
              </DescItem>
              <DescItem label={t('forensic.detail.userAgent')}>{r.user_agent || '–'}</DescItem>
            </dl>
          </Card>
        </div>
        {r.auth_results && (
          <Card>
            <CardHeader title={authResultsHeader} description={t('forensic.detail.authResultsHelp')} />
            <pre className="mx-5 mb-5 overflow-x-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre-wrap text-ink-2 [overflow-wrap:anywhere]">
              {r.auth_results}
            </pre>
          </Card>
        )}
        {r.original_headers && (
          <Card>
            <details className="group">
              <summary className="flex cursor-pointer list-none items-start justify-between gap-3 px-5 py-4 [&::-webkit-details-marker]:hidden">
                <div className="min-w-0">
                  <h2 className="text-[15px] font-medium">{t('forensic.detail.originalHeaders')}</h2>
                  <p className="mt-0.5 text-[13px] text-ink-3">
                    {t('forensic.detail.headerCount', { count: headerLines })}
                    {r.redacted && ` · ${t('forensic.detail.headersKept')}`}
                  </p>
                </div>
                <ChevronDown className="mt-1 size-4 shrink-0 text-ink-3 transition-transform group-open:rotate-180" aria-hidden />
              </summary>
              <pre className="mx-5 mb-5 max-h-[480px] overflow-auto rounded-md bg-surface-2 p-3 font-mono text-xs text-ink-2">
                {r.original_headers}
              </pre>
            </details>
          </Card>
        )}
      </div>
    </>
  )
}

// The header's name, the same in every language.
const authResultsHeader = 'Authentication-Results'

/** Cell is one fact of the summary strip: a label with a badge, and what it means. */
function Cell({ label, badge, children }: { label: string; badge: ReactNode; children: ReactNode }) {
  return (
    <div className="min-w-0 rounded-lg bg-surface px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-[13px] text-ink-2">
        {label}
        {badge}
      </div>
      <div className="mt-2 text-xs text-ink-3">{children}</div>
    </div>
  )
}

/** Results lists DKIM or SPF results with their alignment, or the report's own field when the header has none. */
function Results({ results, fallback }: { results: ForensicAuth[]; fallback: string }) {
  const { t } = useTranslation()
  if (!results.length) return <>{fallback || '–'}</>
  return (
    <ul className="space-y-1">
      {results.map((x, i) => (
        <li key={i} className="flex flex-wrap items-center gap-1.5">
          <Badge tone={x.result === 'pass' ? (x.aligned ? 'good' : 'warning') : 'critical'}>{x.result}</Badge>
          <span className="font-mono text-xs">
            {x.domain || '–'}
            {x.selector && <span className="text-ink-3"> ({x.selector})</span>}
          </span>
          {x.result === 'pass' && !x.aligned && <span className="text-xs text-warning-ink">{t('forensic.detail.notAligned')}</span>}
        </li>
      ))}
    </ul>
  )
}

/** Masked marks a value whose address was masked by redaction. */
function Masked({ on, children }: { on: boolean; children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <>
      {children}
      {on && <span className="ml-1.5 text-xs text-ink-3">{t('forensic.detail.masked')}</span>}
    </>
  )
}
