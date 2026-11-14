import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, EyeOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useParams } from 'react-router'

import { Card, CardHeader, DescItem, ErrorBox, PageHeader, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTime } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { ForensicDetail } from '../lib/types'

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

  return (
    <>
      <Link to={`/o/${orgId}/forensic`} className="mb-3 inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink">
        <ArrowLeft className="size-4" /> Failure reports
      </Link>
      <PageHeader title={r.original_subject || 'Failure report'} description={`Reported by ${r.reporter || 'unknown'}`} />
      {r.redacted && (
        <p className="mb-5 flex items-start gap-2 rounded-md border border-line bg-surface px-4 py-3 text-sm text-ink-2">
          <EyeOff className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
          Personal data was redacted: the part before the @ of each address is masked, and the subject, body and
          headers other than authentication and routing ones were not stored.
        </p>
      )}
      <div className="grid gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader title="Failure" />
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 px-4 py-3 text-sm">
            <DescItem label="Arrival">{fmtDateTime(r.arrival_date)}</DescItem>
            <DescItem label="Feedback type">{r.feedback_type || '–'}</DescItem>
            <DescItem label="Auth failure">{r.auth_failure || '–'}</DescItem>
            <DescItem label="Delivery result">{r.delivery_result || '–'}</DescItem>
            <DescItem label="Identity alignment">{r.identity_alignment || '–'}</DescItem>
            <DescItem label="DKIM">
              {r.dkim_domain ? `${r.dkim_domain}${r.dkim_selector ? ` (${r.dkim_selector})` : ''}` : '–'}
            </DescItem>
            <DescItem label="SPF DNS">{r.spf_dns || '–'}</DescItem>
            <DescItem label="Reporter agent">{r.user_agent || '–'}</DescItem>
          </dl>
        </Card>
        <Card>
          <CardHeader title="Message" />
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 px-4 py-3 text-sm">
            <DescItem label="Source IP">
              <span className="font-mono text-xs">{r.source_ip ?? '–'}</span>
              {r.ptr && <div className="text-xs text-ink-3">{r.ptr}</div>}
              {r.as_org && (
                <div className="text-xs text-ink-3">
                  {r.as_org} (AS{r.asn}) {r.country && `· ${r.country}`}
                </div>
              )}
            </DescItem>
            <DescItem label="Header from">
              <Masked on={r.redacted}>{r.original_from || '–'}</Masked>
            </DescItem>
            <DescItem label="Envelope from">
              <Masked on={r.redacted}>{r.original_mail_from || '–'}</Masked>
            </DescItem>
            <DescItem label="Envelope to">
              <Masked on={r.redacted}>{r.original_rcpt_to || '–'}</Masked>
            </DescItem>
            {r.redacted && (
              <DescItem label="Subject">
                <span className="text-ink-3">Removed</span>
              </DescItem>
            )}
            <DescItem label="Domain">{r.domain || '–'}</DescItem>
          </dl>
        </Card>
      </div>
      {r.auth_results && (
        <Card className="mt-5">
          <CardHeader title="Authentication-Results" />
          <pre className="overflow-x-auto px-4 py-3 font-mono text-xs whitespace-pre-wrap text-ink-2">{r.auth_results}</pre>
        </Card>
      )}
      {r.original_headers && (
        <Card className="mt-5">
          <CardHeader
            title="Original headers"
            description={r.redacted ? 'Only From and the authentication and routing headers were kept.' : undefined}
          />
          <pre className="max-h-[480px] overflow-auto px-4 py-3 font-mono text-xs text-ink-2">{r.original_headers}</pre>
        </Card>
      )}
    </>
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
