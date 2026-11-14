import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Download } from 'lucide-react'
import { Link, useParams } from 'react-router'

import { Badge, Button, Card, CardHeader, DescItem, ErrorBox, PageHeader, PassFail, Spinner, Table, Td, Th } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent, policyTone } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { ReportDetail } from '../lib/types'

export default function ReportDetailPage() {
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const report = useQuery({
    queryKey: ['report', orgId, reportId],
    queryFn: () => api.get<ReportDetail>(`${base}/reports/${reportId}`),
  })

  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data

  return (
    <>
      <Link to={`/o/${orgId}/reports`} className="mb-3 inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink">
        <ArrowLeft className="size-4" /> Aggregate reports
      </Link>
      <PageHeader
        title={`${r.domain} · ${r.reporter_org}`}
        description={`${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <Button onClick={() => void api.download(`${base}/reports/${r.id}/raw`, 'report.xml')}>
              <Download className="size-4" /> Original XML
            </Button>
          ) : (
            <span className="text-xs text-ink-3">Original XML deleted by the data retention settings</span>
          )
        }
      />
      <div className="mb-5 grid gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader title="Report" />
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 px-4 py-3 text-sm">
            <DescItem label="Reporter">{r.reporter_org}</DescItem>
            <DescItem label="Contact">{r.reporter_email || '–'}</DescItem>
            <DescItem label="Report ID">
              <span className="font-mono text-xs break-all">{r.report_id}</span>
            </DescItem>
            <DescItem label="Messages">
              {fmtNumber(r.message_count)} ({fmtPercent(r.compliant_count, r.message_count)} passing)
            </DescItem>
            {r.errors.length > 0 && <DescItem label="Errors">{r.errors.join('; ')}</DescItem>}
          </dl>
        </Card>
        <Card>
          <CardHeader title="Published policy" />
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 px-4 py-3 text-sm">
            <DescItem label="Domain">{r.policy_domain}</DescItem>
            <DescItem label="Policy (p)">
              <Badge tone={policyTone(r.policy_p)} icon={false}>
                {r.policy_p || 'none'}
              </Badge>
            </DescItem>
            <DescItem label="Subdomains (sp)">{r.policy_sp || '–'}</DescItem>
            <DescItem label="Alignment">
              DKIM {r.policy_adkim === 's' ? 'strict' : 'relaxed'}, SPF {r.policy_aspf === 's' ? 'strict' : 'relaxed'}
            </DescItem>
            <DescItem label="Percentage">{r.policy_pct ?? 100}%</DescItem>
          </dl>
        </Card>
      </div>
      <Card>
        <CardHeader title="Records" description={`${r.records.length} sending source rows`} />
        <Table>
          <thead>
            <tr>
              <Th>Source</Th>
              <Th className="text-right">Messages</Th>
              <Th>Disposition</Th>
              <Th>DKIM</Th>
              <Th>SPF</Th>
              <Th>Identifiers</Th>
              <Th>Authentication results</Th>
            </tr>
          </thead>
          <tbody>
            {r.records.map((rec, i) => (
              <tr key={i} className="align-top">
                <Td>
                  <div className="font-mono text-xs">{rec.source_ip}</div>
                  <div className="max-w-56 truncate text-xs text-ink-3" title={rec.ptr}>
                    {rec.ptr || 'no reverse DNS'}
                  </div>
                  {rec.as_org && (
                    <div className="text-xs text-ink-3">
                      {rec.as_org} {rec.country && `· ${rec.country}`}
                    </div>
                  )}
                </Td>
                <Td className="tabular text-right">{fmtNumber(rec.count)}</Td>
                <Td>
                  <Badge tone={rec.disposition === 'none' ? 'neutral' : 'warning'}>{rec.disposition}</Badge>
                  {rec.reasons.map((reason, j) => (
                    <div key={j} className="mt-1 text-xs text-ink-3">
                      {reason.type}
                      {reason.comment && `: ${reason.comment}`}
                    </div>
                  ))}
                </Td>
                <Td>
                  <PassFail pass={rec.dkim_aligned} />
                </Td>
                <Td>
                  <PassFail pass={rec.spf_aligned} />
                </Td>
                <Td className="text-xs text-ink-2">
                  <div>header from: {rec.header_from || '–'}</div>
                  {rec.envelope_from && <div>envelope from: {rec.envelope_from}</div>}
                  {rec.envelope_to && <div>envelope to: {rec.envelope_to}</div>}
                </Td>
                <Td className="text-xs text-ink-2">
                  {rec.dkim_results.map((d, j) => (
                    <div key={`d${j}`}>
                      DKIM {d.domain}
                      {d.selector && <span className="text-ink-3"> ({d.selector})</span>}: <b>{d.result}</b>
                    </div>
                  ))}
                  {rec.spf_results.map((s, j) => (
                    <div key={`s${j}`}>
                      SPF {s.domain}
                      {s.scope && <span className="text-ink-3"> ({s.scope})</span>}: <b>{s.result}</b>
                    </div>
                  ))}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </Card>
    </>
  )
}
