import { useQuery } from '@tanstack/react-query'
import { ChevronDown, EyeOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { useParams } from 'react-router'

import { Badge, Card, CardHeader, DescItem, ErrorBox, PageHeader, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { authFailureLabel, delivery, verdicts } from '../lib/forensic'
import { fmtDateTime } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { ForensicAuth, ForensicDetail } from '../lib/types'

export default function ForensicDetailPage() {
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const report = useQuery({
    queryKey: ['forensic-report', orgId, reportId],
    queryFn: () => api.get<ForensicDetail>(`${base}/forensic/${reportId}`),
  })
  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const title = r.original_subject || (r.redacted ? 'Failure report' : 'No subject')
  const verdict = verdicts[r.verdict] ?? verdicts.unverified
  const outcome = delivery(r.delivery_result)
  const headerLines = r.original_headers ? r.original_headers.split('\n').filter((l) => /^\S[^:]*:/.test(l)).length : 0

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: 'Failure reports', to: `/o/${orgId}/forensic` }, { label: title }]}
        title={title}
        description={[
          r.original_from && `From ${r.original_from}`,
          `reported by ${r.reporter || 'an unknown receiver'}`,
          r.arrival_date && `on ${fmtDateTime(r.arrival_date)}`,
        ]
          .filter(Boolean)
          .join(' · ')
          .replace(/^r/, 'R')}
      />
      <div className="space-y-4">
        {r.redacted && (
          <p className="flex items-start gap-2 rounded-lg bg-surface px-5 py-3 text-sm text-ink-2">
            <EyeOff className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
            Personal data was redacted: the part before the @ of each address is masked, and the subject, body and headers other than
            authentication and routing ones were not stored.
          </p>
        )}
        <div className="grid gap-3 md:grid-cols-3">
          <Cell label="Verdict" badge={<Badge tone={verdict.tone}>{verdict.label}</Badge>}>
            {verdict.help}
          </Cell>
          <Cell label="Delivery" badge={<Badge tone={outcome.tone}>{outcome.label}</Badge>}>
            {outcome.help}
          </Cell>
          <Cell
            label="Source"
            badge={r.asn ? <span className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs text-ink-2">AS{r.asn}</span> : null}
          >
            <span className="block font-mono text-xs text-ink [overflow-wrap:anywhere]">{r.source_ip ?? 'Not reported'}</span>
            {r.ptr && <span className="block [overflow-wrap:anywhere]">{r.ptr}</span>}
            {(r.as_org || r.country) && <span className="block">{[r.as_org, r.country].filter(Boolean).join(' · ')}</span>}
          </Cell>
        </div>
        <div className="grid gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader title="Message" />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm [overflow-wrap:anywhere]">
              <DescItem label="Header from">
                <Masked on={r.redacted}>{r.original_from || '–'}</Masked>
              </DescItem>
              <DescItem label="Envelope from">
                <Masked on={r.redacted}>{r.original_mail_from || '–'}</Masked>
              </DescItem>
              <DescItem label="Envelope to">
                <Masked on={r.redacted}>{r.original_rcpt_to || '–'}</Masked>
              </DescItem>
              <DescItem label="Subject">{r.redacted ? <span className="text-ink-3">Removed</span> : r.original_subject || '–'}</DescItem>
              <DescItem label="Domain">{r.domain || '–'}</DescItem>
              <DescItem label="Arrival">
                <span className="num">{fmtDateTime(r.arrival_date)}</span>
              </DescItem>
            </dl>
          </Card>
          <Card>
            <CardHeader title="Failure" />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm [overflow-wrap:anywhere]">
              <DescItem label="Feedback type">{r.feedback_type || '–'}</DescItem>
              <DescItem label="Auth failure">
                {r.auth_failure
                  .split(/[\s,]+/)
                  .filter(Boolean)
                  .map(authFailureLabel)
                  .join(', ') || '–'}
              </DescItem>
              <DescItem label="Identity alignment">{r.identity_alignment || '–'}</DescItem>
              <DescItem label="DKIM">
                <Results results={r.dkim} fallback={r.dkim_domain ? `${r.dkim_domain}${r.dkim_selector ? ` (${r.dkim_selector})` : ''}` : ''} />
              </DescItem>
              <DescItem label="SPF">
                <Results results={r.spf} fallback={r.spf_dns} />
              </DescItem>
              <DescItem label="Reporter agent">{r.user_agent || '–'}</DescItem>
            </dl>
          </Card>
        </div>
        {r.auth_results && (
          <Card>
            <CardHeader title="Authentication-Results" description="As the receiver recorded it." />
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
                  <h2 className="text-[15px] font-medium">Original headers</h2>
                  <p className="mt-0.5 text-[13px] text-ink-3">
                    {headerLines} {headerLines === 1 ? 'header' : 'headers'}
                    {r.redacted && ' · only From and the authentication and routing headers were kept'}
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
          {x.result === 'pass' && !x.aligned && <span className="text-xs text-warning-ink">not aligned</span>}
        </li>
      ))}
    </ul>
  )
}

/** Masked marks a value whose address was masked by redaction. */
function Masked({ on, children }: { on: boolean; children: ReactNode }) {
  return (
    <>
      {children}
      {on && <span className="ml-1.5 text-xs text-ink-3">(masked)</span>}
    </>
  )
}
