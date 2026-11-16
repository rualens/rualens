import { useQuery } from '@tanstack/react-query'
import { Download, FileCode, LockKeyhole } from 'lucide-react'
import { useMemo } from 'react'
import { useParams } from 'react-router'

import { DataTable } from '../components/DataTable'
import { RawModal } from '../components/RawModal'
import { Badge, Button, Card, CardHeader, DescItem, EmptyState, ErrorBox, Kpi, PageHeader, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import { tlsPolicyLabels, tlsResultLabel, tlsTone } from '../lib/tls'
import type { TLSFailure, TLSPolicy, TLSReportDetail } from '../lib/types'

export default function TLSReportDetailPage() {
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const json = useDialogParam('json')
  const report = useQuery({
    queryKey: ['tls-report', orgId, reportId],
    queryFn: () => api.get<TLSReportDetail>(`${base}/tls-reports/${reportId}`),
  })

  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const sessions = r.successful + r.failed
  const tone = tlsTone(r.successful, r.failed)
  const policies = [...new Set(r.policies.map((p) => p.type))]

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: 'TLS reports', to: `/o/${orgId}/tls` }, { label: `${r.reporter_org} · ${r.domain}` }]}
        title={r.reporter_org}
        description={`${r.domain} · ${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <>
              <Button onClick={() => json.open()}>
                <FileCode className="size-4" aria-hidden /> View JSON
              </Button>
              <Button variant="ghost" onClick={() => void api.download(`${base}/tls-reports/${r.id}/raw`, 'tls-report.json')}>
                <Download className="size-4" aria-hidden /> Download
              </Button>
            </>
          ) : (
            <span className="text-xs text-ink-3">Original JSON deleted by the data retention settings</span>
          )
        }
      />
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          <Kpi label="Sessions" value={fmtNumber(sessions)} caption={`${fmtNumber(r.successful)} successful`} />
          <Kpi
            label="TLS success"
            value={sessions ? fmtPercent(r.successful, sessions) : '–'}
            tone={sessions && tone !== 'neutral' && tone !== 'info' ? tone : undefined}
            caption={r.failed ? `${fmtNumber(r.failed)} failed ${r.failed === 1 ? 'session' : 'sessions'}` : 'No failed sessions'}
          />
          <Kpi
            label={policies.length === 1 ? 'Policy' : 'Policies'}
            value={policies.map((p) => tlsPolicyLabels[p] ?? p).join(', ') || '–'}
            caption={policies.includes('no-policy-found') ? 'TLS was not required' : 'Checked against the published policy'}
          />
        </div>
        <Card>
          <CardHeader title="Report" />
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
            <DescItem label="Reporter">{r.reporter_org}</DescItem>
            <DescItem label="Contact">
              <span className="[overflow-wrap:anywhere]">{r.contact_info || '–'}</span>
            </DescItem>
            <DescItem label="Report ID">
              <span className="font-mono text-xs [overflow-wrap:anywhere]">{r.report_id}</span>
            </DescItem>
          </dl>
        </Card>
        {r.policies.map((p, i) => (
          <PolicyCard key={i} policy={p} reporter={r.reporter_org} />
        ))}
      </div>
      {r.raw_available && (
        <RawModal path={`${base}/tls-reports/${r.id}/raw`} title="Original JSON" filename="tls-report.json" open={json.isOpen} onClose={json.close} />
      )}
    </>
  )
}

const failureCol = columnHelper<TLSFailure>()

function PolicyCard({ policy: p, reporter }: { policy: TLSPolicy; reporter: string }) {
  const sessions = p.successful + p.failed
  const columns = useMemo(
    () =>
      failureCol.columns([
        failureCol.accessor('result_type', {
          header: 'Result',
          meta: { primary: true },
          cell: (c) => <Badge tone="critical">{tlsResultLabel(c.getValue())}</Badge>,
        }),
        failureCol.accessor('sending_mta_ip', {
          header: 'Sending MTA',
          cell: (c) => <span className="font-mono text-xs">{c.getValue() ?? '–'}</span>,
        }),
        failureCol.accessor('receiving_mx', {
          header: 'Receiving MX',
          cell: ({ row: { original: f } }) => (
            <span className="font-mono text-xs [overflow-wrap:anywhere]">
              {f.receiving_mx || '–'}
              {f.receiving_ip && <span className="block text-ink-3">{f.receiving_ip}</span>}
            </span>
          ),
        }),
        failureCol.accessor('sessions', { header: 'Sessions', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        failureCol.display({
          id: 'details',
          header: 'Details',
          cell: ({ row: { original: f } }) => (
            <div className="max-w-80 text-xs text-ink-2 [overflow-wrap:anywhere]">
              {f.reason_code && <div>{f.reason_code}</div>}
              {f.additional_info &&
                (/^https?:\/\//.test(f.additional_info) ? (
                  <a href={f.additional_info} target="_blank" rel="noreferrer noopener" className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
                    {f.additional_info}
                  </a>
                ) : (
                  <div>{f.additional_info}</div>
                ))}
              {!f.reason_code && !f.additional_info && <span className="text-ink-3">–</span>}
            </div>
          ),
        }),
      ]),
    [],
  )
  return (
    <Card>
      <CardHeader
        title={`${tlsPolicyLabels[p.type] ?? p.type} · ${p.domain}`}
        description={`${fmtNumber(sessions)} ${sessions === 1 ? 'session' : 'sessions'}`}
        actions={<Badge tone={tlsTone(p.successful, p.failed)}>{p.failed ? `${fmtNumber(p.failed)} failed` : 'All succeeded'}</Badge>}
      />
      {(p.mx_hosts.length > 0 || p.strings.length > 0) && (
        <div className="grid gap-4 border-t border-line px-5 py-3 text-sm md:grid-cols-2">
          {p.mx_hosts.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">MX hosts</div>
              <div className="font-mono text-xs [overflow-wrap:anywhere]">
                {p.mx_hosts.map((mx) => (
                  <div key={mx}>{mx}</div>
                ))}
              </div>
            </div>
          )}
          {p.strings.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">Policy as seen by the sender</div>
              <pre className="font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{p.strings.join('\n')}</pre>
            </div>
          )}
        </div>
      )}
      {p.failures.length > 0 ? (
        <DataTable label="Failed sessions" columns={columns} data={p.failures} rowKey={(f) => `${f.result_type}/${f.sending_mta_ip}/${f.receiving_mx}/${f.receiving_ip}`} sortable={false} />
      ) : p.failed > 0 ? (
        <p className="border-t border-line px-5 py-3 text-sm text-ink-3">The reporter gave no details about the failures.</p>
      ) : (
        <div className="border-t border-line">
          <EmptyState icon={<LockKeyhole />} title="No failed sessions">
            Every server {reporter} saw delivering mail to {p.domain} negotiated TLS.
          </EmptyState>
        </div>
      )}
    </Card>
  )
}
