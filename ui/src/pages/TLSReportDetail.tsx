import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Download } from 'lucide-react'
import { Link, useParams } from 'react-router'

import { Badge, Button, Card, CardHeader, DescItem, ErrorBox, PageHeader, Spinner, Table, Td, Th } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { tlsPolicyLabels, tlsResultLabel, tlsTone } from '../lib/tls'
import type { TLSPolicy, TLSReportDetail } from '../lib/types'

export default function TLSReportDetailPage() {
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const report = useQuery({
    queryKey: ['tls-report', orgId, reportId],
    queryFn: () => api.get<TLSReportDetail>(`${base}/tls-reports/${reportId}`),
  })

  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const sessions = r.successful + r.failed

  return (
    <>
      <Link to={`/o/${orgId}/tls`} className="mb-3 inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink">
        <ArrowLeft className="size-4" /> TLS reports
      </Link>
      <PageHeader
        title={`${r.domain} · ${r.reporter_org}`}
        description={`${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <Button onClick={() => void api.download(`${base}/tls-reports/${r.id}/raw`, 'tls-report.json')}>
              <Download className="size-4" /> Original JSON
            </Button>
          ) : (
            <span className="text-xs text-ink-3">Original JSON deleted by the data retention settings</span>
          )
        }
      />
      <Card className="mb-5">
        <CardHeader title="Report" />
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 px-4 py-3 text-sm">
          <DescItem label="Reporter">{r.reporter_org}</DescItem>
          <DescItem label="Contact">{r.contact_info || '–'}</DescItem>
          <DescItem label="Report ID">
            <span className="font-mono text-xs break-all">{r.report_id}</span>
          </DescItem>
          <DescItem label="Sessions">
            <span className="flex flex-wrap items-center gap-2">
              {fmtNumber(sessions)}
              <Badge tone={tlsTone(r.successful, r.failed)}>
                {r.failed ? `${fmtNumber(r.failed)} failed (${fmtPercent(r.failed, sessions)})` : 'all succeeded'}
              </Badge>
            </span>
          </DescItem>
        </dl>
      </Card>
      <div className="space-y-5">
        {r.policies.map((p, i) => (
          <PolicyCard key={i} policy={p} />
        ))}
      </div>
    </>
  )
}

function PolicyCard({ policy: p }: { policy: TLSPolicy }) {
  const sessions = p.successful + p.failed
  return (
    <Card>
      <CardHeader
        title={`${tlsPolicyLabels[p.type] ?? p.type} · ${p.domain}`}
        description={`${fmtNumber(sessions)} sessions`}
        actions={
          <Badge tone={tlsTone(p.successful, p.failed)}>
            {p.failed ? `${fmtNumber(p.failed)} failed` : 'all succeeded'}
          </Badge>
        }
      />
      {(p.mx_hosts.length > 0 || p.strings.length > 0) && (
        <div className="grid gap-4 border-b border-line px-4 py-3 text-sm md:grid-cols-2">
          {p.mx_hosts.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">MX hosts</div>
              <div className="font-mono text-xs break-all">
                {p.mx_hosts.map((mx) => (
                  <div key={mx}>{mx}</div>
                ))}
              </div>
            </div>
          )}
          {p.strings.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">Policy as seen by the sender</div>
              <pre className="font-mono text-xs whitespace-pre-wrap break-all">{p.strings.join('\n')}</pre>
            </div>
          )}
        </div>
      )}
      {p.failures.length > 0 ? (
        <Table>
          <thead>
            <tr>
              <Th>Result</Th>
              <Th>Receiving MX</Th>
              <Th>Sending MTA</Th>
              <Th className="text-right">Sessions</Th>
              <Th>Details</Th>
            </tr>
          </thead>
          <tbody>
            {p.failures.map((f, i) => (
              <tr key={i}>
                <Td>
                  <Badge tone="critical">{tlsResultLabel(f.result_type)}</Badge>
                </Td>
                <Td className="font-mono text-xs">
                  {f.receiving_mx || '–'}
                  {f.receiving_ip && <div className="text-ink-3">{f.receiving_ip}</div>}
                </Td>
                <Td className="font-mono text-xs">{f.sending_mta_ip ?? '–'}</Td>
                <Td className="tabular text-right">{fmtNumber(f.sessions)}</Td>
                <Td className="max-w-80 text-xs text-ink-2">
                  {f.reason_code && <div>{f.reason_code}</div>}
                  {f.additional_info &&
                    (/^https?:\/\//.test(f.additional_info) ? (
                      <a href={f.additional_info} target="_blank" rel="noreferrer noopener" className="break-all text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
                        {f.additional_info}
                      </a>
                    ) : (
                      <div className="break-all">{f.additional_info}</div>
                    ))}
                  {!f.reason_code && !f.additional_info && '–'}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      ) : (
        p.failed > 0 && <p className="px-4 py-3 text-sm text-ink-3">The reporter gave no details about the failures.</p>
      )}
    </Card>
  )
}
