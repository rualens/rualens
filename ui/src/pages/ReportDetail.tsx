import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight, Download, FileCode } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'

import { DataTable } from '../components/DataTable'
import { RawModal } from '../components/RawModal'
import { ApprovedChip } from '../components/SenderStatus'
import { Badge, Button, Card, CardHeader, DescItem, ErrorBox, Kpi, PageHeader, PassFail, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent, fmtRate, meterTone, ratio } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import type { ReportDetail, ReportRecord } from '../lib/types'

const col = columnHelper<ReportRecord>()
const passes = (r: ReportRecord) => r.dkim_aligned || r.spf_aligned
const sum = (rs: ReportRecord[]) => rs.reduce((n, r) => n + r.count, 0)
/** A receiver override, such as forwarded or local_policy, from the record's reasons. */
const override = (r: ReportRecord) => r.reasons.find((x) => x.type)?.type

function Tag({ children }: { children: string }) {
  return <span className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs whitespace-nowrap text-ink-2">{children}</span>
}

export default function ReportDetailPage() {
  const { t } = useTranslation()
  const { reportId = '' } = useParams()
  const { orgId, base } = useOrg()
  const xml = useDialogParam('xml')
  const report = useQuery({
    queryKey: ['report', orgId, reportId],
    queryFn: () => api.get<ReportDetail>(`${base}/reports/${reportId}`),
  })
  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('source_ip', {
          header: t('forensic.detail.source'),
          meta: { primary: true },
          cell: ({ row: { original: r } }) => <RecordSource r={r} />,
        }),
        col.accessor('count', { header: t('reports.messages'), meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.accessor('disposition', {
          header: t('report.disposition'),
          cell: ({ row: { original: r } }) => (
            <div className="space-y-1">
              <Tag>{r.disposition}</Tag>
              {r.reasons.map((x, i) => (
                <div key={i} className="text-xs text-ink-3">
                  {x.comment ? t('report.overrideComment', { type: x.type, comment: x.comment }) : t('report.override', { type: x.type })}
                </div>
              ))}
            </div>
          ),
        }),
        col.accessor('dkim_aligned', { header: t('forensic.authFailure.dkim'), cell: (c) => <PassFail pass={c.getValue()} /> }),
        col.accessor('spf_aligned', { header: t('forensic.authFailure.spf'), cell: (c) => <PassFail pass={c.getValue()} /> }),
        col.display({
          id: 'identifiers',
          header: t('report.identifiers'),
          cell: ({ row: { original: r } }) => (
            <div className="text-xs [overflow-wrap:anywhere] text-ink-2">
              <div>{t('report.headerFrom', { value: r.header_from || '–' })}</div>
              {r.envelope_from && <div className="text-ink-3">{t('report.envelopeFrom', { value: r.envelope_from })}</div>}
              {r.envelope_to && <div className="text-ink-3">{t('report.envelopeTo', { value: r.envelope_to })}</div>}
            </div>
          ),
        }),
        col.display({ id: 'results', header: t('report.authResults'), cell: ({ row: { original: r } }) => <Results r={r} /> }),
      ]),
    [t],
  )

  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const failing = r.records.filter((x) => !passes(x))
  const failed = sum(failing)
  const rejected = sum(r.records.filter((x) => x.disposition === 'reject'))
  const quarantined = sum(r.records.filter((x) => x.disposition === 'quarantine'))
  const overridden = sum(r.records.filter((x) => !passes(x) && x.disposition === 'none' && override(x)))
  const dkimOnly = r.records.every((x) => !passes(x) || x.spf_aligned) ? t('report.passedBoth') : t('report.passedDkim')
  const outcomes = [
    rejected && t('report.rejected', { count: rejected }),
    quarantined && t('report.quarantined', { count: quarantined }),
    overridden && t('report.overridden', { count: overridden }),
  ].filter(Boolean)

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: t('nav.aggregate'), to: `/o/${orgId}/reports` }, { label: `${r.reporter_org} · ${r.domain}` }]}
        title={r.reporter_org}
        description={`${r.domain} · ${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <>
              <Button onClick={() => xml.open()}>
                <FileCode className="size-4" aria-hidden /> {t('report.viewXml')}
              </Button>
              <Button variant="ghost" onClick={() => void api.download(`${base}/reports/${r.id}/raw`, 'report.xml')}>
                <Download className="size-4" aria-hidden /> {t('tlsReport.download')}
              </Button>
            </>
          ) : (
            <span className="text-xs text-ink-3">{t('report.xmlDeleted')}</span>
          )
        }
      />
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          <Kpi
            label={t('reports.messages')}
            value={fmtNumber(r.message_count)}
            caption={t('report.recordCount', { count: r.records.length })}
          />
          <Kpi
            label={t('reports.dmarcPass')}
            value={r.message_count ? fmtPercent(r.compliant_count, r.message_count) : '–'}
            tone={r.message_count ? meterTone(ratio(r.compliant_count, r.message_count)) : undefined}
            caption={failed ? t('report.messagesFailed', { count: failed }) : dkimOnly}
          />
          <Kpi
            label={t('report.blocked')}
            value={fmtNumber(rejected + quarantined)}
            tone={rejected + quarantined ? 'warning' : undefined}
            caption={outcomes.join(' · ') || t('report.deliveredNormally')}
          />
        </div>
        <div className="grid gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader title={t('tlsPage.reporter')} />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
              <DescItem label={t('report.organization')}>{r.reporter_org}</DescItem>
              <DescItem label={t('tlsReport.contact')}>
                <span className="break-all">{r.reporter_email || '–'}</span>
              </DescItem>
              <DescItem label={t('tlsReport.reportId')}>
                <span className="font-mono text-xs break-all">{r.report_id}</span>
              </DescItem>
              {r.reporter_extra && (
                <DescItem label={t('report.extra')}>
                  <span className="break-all">{r.reporter_extra}</span>
                </DescItem>
              )}
              {r.errors.length > 0 && <DescItem label={t('report.errors')}>{r.errors.join('; ')}</DescItem>}
            </dl>
          </Card>
          <Card>
            <CardHeader
              title={t('report.publishedPolicy')}
              actions={
                <Link
                  to={`/o/${orgId}/domains/${r.domain_id}`}
                  className="inline-flex items-center gap-1 rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs text-ink hover:underline"
                  title={t('report.openDomain', { domain: r.domain })}
                >
                  {r.policy_domain || r.domain} <ArrowUpRight className="size-3.5" aria-hidden />
                </Link>
              }
            />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
              <DescItem label={t('report.policy')}>
                <Tag>{`p=${r.policy_p || 'none'}`}</Tag>
              </DescItem>
              <DescItem label={t('report.subdomains')}>
                {r.policy_sp ? <Tag>{`sp=${r.policy_sp}`}</Tag> : <span className="text-ink-3">{t('report.asP')}</span>}
              </DescItem>
              <DescItem label={t('report.alignment')}>
                {t('report.alignmentModes', {
                  dkim: r.policy_adkim === 's' ? t('report.strict') : t('report.relaxed'),
                  spf: r.policy_aspf === 's' ? t('report.strict') : t('report.relaxed'),
                })}
              </DescItem>
              <DescItem label={t('report.percentage')}>
                <span className="num">{fmtRate(r.policy_pct ?? 100, 0)}</span>
              </DescItem>
            </dl>
          </Card>
        </div>
        <Card>
          <CardHeader
            title={t('report.records')}
            description={
              failing.length
                ? t('report.sourcesFailing', { count: r.records.length, failing: failing.length })
                : t('report.sources', { count: r.records.length })
            }
          />
          <DataTable
            label={t('report.records')}
            columns={columns}
            data={r.records}
            rowKey={(x) => `${x.source_ip}/${x.disposition}/${x.dkim_aligned}/${x.spf_aligned}/${x.header_from}/${x.envelope_from}`}
            sortable={false}
            rowClassName={(x) => (!passes(x) && !x.approved && !override(x) ? 'failing' : undefined)}
          />
        </Card>
      </div>
      {r.raw_available && (
        <RawModal
          path={`${base}/reports/${r.id}/raw`}
          title={t('report.originalXml')}
          description={t('report.rawDescription', {
            reporter: r.reporter_org,
            domain: r.domain,
            from: fmtDateTimeUTC(r.date_begin),
            to: fmtDateTimeUTC(r.date_end),
            id: r.report_id,
          })}
          filename="report.xml"
          open={xml.isOpen}
          onClose={xml.close}
        />
      )}
    </>
  )
}

/** RecordSource shows the sending server and how its sender stands. */
function RecordSource({ r }: { r: ReportRecord }) {
  const { t } = useTranslation()
  const fail = !passes(r)
  const why = override(r)
  return (
    <div className="min-w-0">
      <div className="font-mono text-xs break-all">{r.source_ip}</div>
      <div className="max-w-64 truncate text-xs text-ink-3" title={r.ptr}>
        {r.ptr || t('report.noPtr')}
      </div>
      {(r.as_org || r.country) && <div className="text-xs text-ink-3">{[r.country, r.as_org].filter(Boolean).join(' · ')}</div>}
      <div className="mt-1 flex flex-wrap gap-1">
        {r.approved ? (
          <ApprovedChip />
        ) : fail && why ? (
          <Badge tone="info">{t('report.overrideBadge', { type: why })}</Badge>
        ) : (
          fail && <Badge tone="critical">{t('report.unapprovedFailing')}</Badge>
        )}
      </div>
    </div>
  )
}

/** Results lists the DKIM and SPF results, calling out passes that do not align and unsigned mail. */
function Results({ r }: { r: ReportRecord }) {
  const { t } = useTranslation()
  return (
    <div className="space-y-0.5 text-xs [overflow-wrap:anywhere] text-ink-2">
      {r.dkim_results.length === 0 ? (
        <div>
          DKIM <b>{'none'}</b> <span className="text-critical-ink">{t('report.notSigned')}</span>
        </div>
      ) : (
        r.dkim_results.map((d, i) => (
          <div key={`d${i}`}>
            DKIM {d.domain}
            {d.selector && <span className="text-ink-3"> ({d.selector})</span>} <b>{d.result}</b>
            {d.result === 'pass' && !r.dkim_aligned && <span className="text-warning-ink"> {t('forensic.detail.notAligned')}</span>}
          </div>
        ))
      )}
      {r.spf_results.map((s, i) => (
        <div key={`s${i}`}>
          SPF {s.domain}
          {s.scope && <span className="text-ink-3"> ({s.scope})</span>} <b>{s.result}</b>
          {s.result === 'pass' && !r.spf_aligned && <span className="text-warning-ink"> {t('forensic.detail.notAligned')}</span>}
        </div>
      ))}
    </div>
  )
}
