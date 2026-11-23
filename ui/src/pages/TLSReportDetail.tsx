import { useQuery } from '@tanstack/react-query'
import { Download, FileCode, LockKeyhole } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'

import { DataTable } from '../components/DataTable'
import { RawModal } from '../components/RawModal'
import { Badge, Button, Card, CardHeader, DescItem, EmptyState, ErrorBox, Kpi, PageHeader, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import { tlsPolicyLabel, tlsResultLabel, tlsTone } from '../lib/tls'
import type { TLSFailure, TLSPolicy, TLSReportDetail } from '../lib/types'

export default function TLSReportDetailPage() {
  const { t } = useTranslation()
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
        breadcrumb={[{ label: t('nav.tls'), to: `/o/${orgId}/tls` }, { label: `${r.reporter_org} · ${r.domain}` }]}
        title={r.reporter_org}
        description={`${r.domain} · ${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <>
              <Button onClick={() => json.open()}>
                <FileCode className="size-4" aria-hidden /> {t('tlsReport.viewJson')}
              </Button>
              <Button variant="ghost" onClick={() => void api.download(`${base}/tls-reports/${r.id}/raw`, 'tls-report.json')}>
                <Download className="size-4" aria-hidden /> {t('tlsReport.download')}
              </Button>
            </>
          ) : (
            <span className="text-xs text-ink-3">{t('tlsReport.jsonDeleted')}</span>
          )
        }
      />
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          <Kpi label={t('tlsPage.sessions')} value={fmtNumber(sessions)} caption={t('tlsReport.successful', { count: r.successful })} />
          <Kpi
            label={t('charts.tlsSuccess')}
            value={sessions ? fmtPercent(r.successful, sessions) : '–'}
            tone={sessions ? tone : undefined}
            caption={r.failed ? t('tlsPage.failedSessions', { count: r.failed }) : t('tlsPage.noFailedSessions')}
          />
          <Kpi
            label={t('tlsReport.policyCount', { count: policies.length })}
            value={policies.map(tlsPolicyLabel).join(', ') || '–'}
            caption={policies.includes('no-policy-found') ? t('tlsReport.notRequired') : t('tlsReport.checked')}
          />
        </div>
        <Card>
          <CardHeader title={t('tlsReport.report')} />
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
            <DescItem label={t('tlsPage.reporter')}>{r.reporter_org}</DescItem>
            <DescItem label={t('tlsReport.contact')}>
              <span className="[overflow-wrap:anywhere]">{r.contact_info || '–'}</span>
            </DescItem>
            <DescItem label={t('tlsReport.reportId')}>
              <span className="font-mono text-xs [overflow-wrap:anywhere]">{r.report_id}</span>
            </DescItem>
          </dl>
        </Card>
        {r.policies.map((p, i) => (
          <PolicyCard key={i} policy={p} reporter={r.reporter_org} />
        ))}
      </div>
      {r.raw_available && (
        <RawModal
          path={`${base}/tls-reports/${r.id}/raw`}
          title={t('tlsReport.originalJson')}
          description={t('report.rawDescription', {
            reporter: r.reporter_org,
            domain: r.domain,
            from: fmtDateTimeUTC(r.date_begin),
            to: fmtDateTimeUTC(r.date_end),
            id: r.report_id,
          })}
          filename="tls-report.json"
          open={json.isOpen}
          onClose={json.close}
        />
      )}
    </>
  )
}

const failureCol = columnHelper<TLSFailure>()

function PolicyCard({ policy: p, reporter }: { policy: TLSPolicy; reporter: string }) {
  const { t } = useTranslation()
  const sessions = p.successful + p.failed
  const columns = useMemo(
    () =>
      failureCol.columns([
        failureCol.accessor('result_type', {
          header: t('tlsPage.result'),
          meta: { primary: true },
          cell: (c) => <Badge tone="critical">{tlsResultLabel(c.getValue())}</Badge>,
        }),
        failureCol.accessor('sending_mta_ip', {
          header: t('tlsReport.sendingMta'),
          cell: (c) => <span className="font-mono text-xs">{c.getValue() ?? '–'}</span>,
        }),
        failureCol.accessor('receiving_mx', {
          header: t('tlsReport.receivingMx'),
          cell: ({ row: { original: f } }) => (
            <span className="font-mono text-xs [overflow-wrap:anywhere]">
              {f.receiving_mx || '–'}
              {f.receiving_ip && <span className="block text-ink-3">{f.receiving_ip}</span>}
            </span>
          ),
        }),
        failureCol.accessor('sessions', { header: t('tlsPage.sessions'), meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        failureCol.display({
          id: 'details',
          header: t('tlsReport.details'),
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
    [t],
  )
  return (
    <Card>
      <CardHeader
        title={`${tlsPolicyLabel(p.type)} · ${p.domain}`}
        description={t('tlsReport.sessionCount', { count: sessions })}
        actions={
          <Badge tone={tlsTone(p.successful, p.failed)}>
            {p.failed ? t('tlsPage.failedCount', { count: p.failed }) : t('tlsReport.allSucceeded')}
          </Badge>
        }
      />
      {(p.mx_hosts.length > 0 || p.strings.length > 0) && (
        <div className="grid gap-4 border-t border-line px-5 py-3 text-sm md:grid-cols-2">
          {p.mx_hosts.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">{t('tlsReport.mxHosts')}</div>
              <div className="font-mono text-xs [overflow-wrap:anywhere]">
                {p.mx_hosts.map((mx) => (
                  <div key={mx}>{mx}</div>
                ))}
              </div>
            </div>
          )}
          {p.strings.length > 0 && (
            <div>
              <div className="mb-1 text-xs text-ink-3">{t('tlsReport.policySeen')}</div>
              <pre className="font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{p.strings.join('\n')}</pre>
            </div>
          )}
        </div>
      )}
      {p.failures.length > 0 ? (
        <DataTable label={t('tlsReport.failedSessions')} columns={columns} data={p.failures} rowKey={(f) => `${f.result_type}/${f.sending_mta_ip}/${f.receiving_mx}/${f.receiving_ip}`} sortable={false} />
      ) : p.failed > 0 ? (
        <p className="border-t border-line px-5 py-3 text-sm text-ink-3">{t('tlsReport.noDetails')}</p>
      ) : (
        <div className="border-t border-line">
          <EmptyState icon={<LockKeyhole />} title={t('tlsPage.noFailedSessions')}>
            {t('tlsReport.allNegotiated', { reporter, domain: p.domain })}
          </EmptyState>
        </div>
      )}
    </Card>
  )
}
