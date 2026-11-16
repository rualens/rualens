import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight, Download, FileCode } from 'lucide-react'
import { useMemo } from 'react'
import { Link, useParams } from 'react-router'

import { CopyButton } from '../components/CopyButton'
import { DataTable } from '../components/DataTable'
import { ApprovedChip } from '../components/SenderStatus'
import { Badge, Button, Card, CardHeader, DescItem, ErrorBox, Kpi, Modal, PageHeader, PassFail, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtDateTimeUTC, fmtNumber, fmtPercent, meterTone, ratio } from '../lib/format'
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
          header: 'Source',
          meta: { primary: true },
          cell: ({ row: { original: r } }) => <RecordSource r={r} />,
        }),
        col.accessor('count', { header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.accessor('disposition', {
          header: 'Disposition',
          cell: ({ row: { original: r } }) => (
            <div className="space-y-1">
              <Tag>{r.disposition}</Tag>
              {r.reasons.map((x, i) => (
                <div key={i} className="text-xs text-ink-3">
                  override: {x.type}
                  {x.comment && ` (${x.comment})`}
                </div>
              ))}
            </div>
          ),
        }),
        col.accessor('dkim_aligned', { header: 'DKIM', cell: (c) => <PassFail pass={c.getValue()} /> }),
        col.accessor('spf_aligned', { header: 'SPF', cell: (c) => <PassFail pass={c.getValue()} /> }),
        col.display({
          id: 'identifiers',
          header: 'Identifiers',
          cell: ({ row: { original: r } }) => (
            <div className="text-xs [overflow-wrap:anywhere] text-ink-2">
              <div>header from {r.header_from || '–'}</div>
              {r.envelope_from && <div className="text-ink-3">envelope from {r.envelope_from}</div>}
              {r.envelope_to && <div className="text-ink-3">envelope to {r.envelope_to}</div>}
            </div>
          ),
        }),
        col.display({ id: 'results', header: 'Authentication results', cell: ({ row: { original: r } }) => <Results r={r} /> }),
      ]),
    [],
  )

  if (report.isPending) return <Spinner />
  if (report.error) return <ErrorBox error={report.error} />
  const r = report.data
  const failing = r.records.filter((x) => !passes(x))
  const failed = sum(failing)
  const rejected = sum(r.records.filter((x) => x.disposition === 'reject'))
  const quarantined = sum(r.records.filter((x) => x.disposition === 'quarantine'))
  const overridden = sum(r.records.filter((x) => !passes(x) && x.disposition === 'none' && override(x)))
  const dkimOnly = r.records.every((x) => !passes(x) || x.spf_aligned) ? 'Passed DKIM and SPF' : 'Passed through DKIM'

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: 'Aggregate reports', to: `/o/${orgId}/reports` }, { label: `${r.reporter_org} · ${r.domain}` }]}
        title={r.reporter_org}
        description={`${r.domain} · ${fmtDateTimeUTC(r.date_begin)} – ${fmtDateTimeUTC(r.date_end)}`}
        actions={
          r.raw_available ? (
            <>
              <Button onClick={() => xml.open()}>
                <FileCode className="size-4" /> View XML
              </Button>
              <Button variant="ghost" onClick={() => void api.download(`${base}/reports/${r.id}/raw`, 'report.xml')}>
                <Download className="size-4" /> Download
              </Button>
            </>
          ) : (
            <span className="text-xs text-ink-3">Original XML deleted by the data retention settings</span>
          )
        }
      />
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-3">
          <Kpi
            label="Messages"
            value={fmtNumber(r.message_count)}
            caption={`${fmtNumber(r.records.length)} ${r.records.length === 1 ? 'record' : 'records'}`}
          />
          <Kpi
            label="DMARC pass"
            value={r.message_count ? fmtPercent(r.compliant_count, r.message_count) : '–'}
            tone={r.message_count ? meterTone(ratio(r.compliant_count, r.message_count)) : undefined}
            caption={failed ? `${fmtNumber(failed)} ${failed === 1 ? 'message' : 'messages'} failed` : dkimOnly}
          />
          <Kpi
            label="Rejected or quarantined"
            value={fmtNumber(rejected + quarantined)}
            tone={rejected + quarantined ? 'warning' : undefined}
            caption={
              [rejected && `${fmtNumber(rejected)} rejected`, quarantined && `${fmtNumber(quarantined)} quarantined`, overridden && `${fmtNumber(overridden)} delivered by local policy`]
                .filter(Boolean)
                .join(' · ') || 'Delivered normally'
            }
          />
        </div>
        <div className="grid gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader title="Reporter" />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
              <DescItem label="Organization">{r.reporter_org}</DescItem>
              <DescItem label="Contact">
                <span className="break-all">{r.reporter_email || '–'}</span>
              </DescItem>
              <DescItem label="Report ID">
                <span className="font-mono text-xs break-all">{r.report_id}</span>
              </DescItem>
              {r.reporter_extra && (
                <DescItem label="Extra">
                  <span className="break-all">{r.reporter_extra}</span>
                </DescItem>
              )}
              {r.errors.length > 0 && <DescItem label="Errors">{r.errors.join('; ')}</DescItem>}
            </dl>
          </Card>
          <Card>
            <CardHeader
              title="Published policy"
              actions={
                <Link
                  to={`/o/${orgId}/domains/${r.domain_id}`}
                  className="inline-flex items-center gap-1 rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs text-ink hover:underline"
                  title={`Open ${r.domain}`}
                >
                  {r.policy_domain || r.domain} <ArrowUpRight className="size-3.5" aria-hidden />
                </Link>
              }
            />
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 px-5 pb-4 text-sm">
              <DescItem label="Policy">
                <Tag>{`p=${r.policy_p || 'none'}`}</Tag>
              </DescItem>
              <DescItem label="Subdomains">{r.policy_sp ? <Tag>{`sp=${r.policy_sp}`}</Tag> : <span className="text-ink-3">as p</span>}</DescItem>
              <DescItem label="Alignment">
                DKIM {r.policy_adkim === 's' ? 'strict' : 'relaxed'} · SPF {r.policy_aspf === 's' ? 'strict' : 'relaxed'}
              </DescItem>
              <DescItem label="Percentage">
                <span className="num">{r.policy_pct ?? 100}%</span>
              </DescItem>
            </dl>
          </Card>
        </div>
        <Card>
          <CardHeader
            title="Records"
            description={`${fmtNumber(r.records.length)} sending ${r.records.length === 1 ? 'source' : 'sources'} in this report${failing.length ? `, ${fmtNumber(failing.length)} failing DMARC` : ''}.`}
          />
          <DataTable
            label="Records"
            columns={columns}
            data={r.records}
            rowKey={(x) => `${x.source_ip}/${x.disposition}/${x.dkim_aligned}/${x.spf_aligned}/${x.header_from}/${x.envelope_from}`}
            sortable={false}
            rowClassName={(x) => (!passes(x) && !x.approved && !override(x) ? 'failing' : undefined)}
          />
        </Card>
      </div>
      {r.raw_available && <XMLModal reportId={r.id} open={xml.isOpen} onClose={xml.close} />}
    </>
  )
}

/** RecordSource shows the sending server and how its sender stands. */
function RecordSource({ r }: { r: ReportRecord }) {
  const fail = !passes(r)
  const why = override(r)
  return (
    <div className="min-w-0">
      <div className="font-mono text-xs break-all">{r.source_ip}</div>
      <div className="max-w-64 truncate text-xs text-ink-3" title={r.ptr}>
        {r.ptr || 'No reverse DNS'}
      </div>
      {(r.as_org || r.country) && <div className="text-xs text-ink-3">{[r.country, r.as_org].filter(Boolean).join(' · ')}</div>}
      <div className="mt-1 flex flex-wrap gap-1">
        {r.approved ? (
          <ApprovedChip />
        ) : fail && why ? (
          <Badge tone="info">{`Override: ${why}`}</Badge>
        ) : (
          fail && <Badge tone="critical">Unapproved, failing</Badge>
        )}
      </div>
    </div>
  )
}

/** Results lists the DKIM and SPF results, calling out passes that do not align and unsigned mail. */
function Results({ r }: { r: ReportRecord }) {
  return (
    <div className="space-y-0.5 text-xs [overflow-wrap:anywhere] text-ink-2">
      {r.dkim_results.length === 0 ? (
        <div>
          DKIM <b>none</b> <span className="text-critical-ink">not signed</span>
        </div>
      ) : (
        r.dkim_results.map((d, i) => (
          <div key={`d${i}`}>
            DKIM {d.domain}
            {d.selector && <span className="text-ink-3"> ({d.selector})</span>} <b>{d.result}</b>
            {d.result === 'pass' && !r.dkim_aligned && <span className="text-warning-ink"> not aligned</span>}
          </div>
        ))
      )}
      {r.spf_results.map((s, i) => (
        <div key={`s${i}`}>
          SPF {s.domain}
          {s.scope && <span className="text-ink-3"> ({s.scope})</span>} <b>{s.result}</b>
          {s.result === 'pass' && !r.spf_aligned && <span className="text-warning-ink"> not aligned</span>}
        </div>
      ))}
    </div>
  )
}

/** XMLModal shows the original report, with Copy and Download. */
function XMLModal({ reportId, open, onClose }: { reportId: string; open: boolean; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const xml = useQuery({
    queryKey: ['report-xml', orgId, reportId],
    queryFn: () => api.text(`${base}/reports/${reportId}/raw`),
    enabled: open,
    staleTime: Infinity,
  })
  return (
    <Modal
      open={open}
      onClose={onClose}
      closeOnNavigate={false}
      wide="xl"
      title="Original XML"
      footer={
        <>
          {xml.data && <CopyButton text={xml.data} />}
          <Button onClick={() => void api.download(`${base}/reports/${reportId}/raw`, 'report.xml')}>
            <Download className="size-4" /> Download
          </Button>
        </>
      }
    >
      {xml.isPending ? (
        <Spinner />
      ) : xml.error ? (
        <ErrorBox error={xml.error} />
      ) : (
        <pre className="max-h-[60vh] overflow-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre">{xml.data}</pre>
      )}
    </Modal>
  )
}
