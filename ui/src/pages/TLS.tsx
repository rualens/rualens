import { useQuery } from '@tanstack/react-query'
import { LockKeyhole } from 'lucide-react'
import { useMemo } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { TLSRateChart } from '../components/StatsCharts'
import { Card, CardHeader, Delta, EmptyState, ErrorBox, Kpi, PageHeader, Pagination, RateBar, Spinner } from '../components/ui'
import { api, qs } from '../lib/api'
import { previousRange } from '../lib/filters'
import { fmtCompact, fmtDate, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { columnHelper } from '../lib/table'
import { tlsPolicyLabels, tlsResultLabel, tlsTone } from '../lib/tls'
import type { Page, TLSCount, TLSReportSummary, TLSStats } from '../lib/types'

const pageSize = 50

/** useTLSStats loads the TLS statistics of a period. */
function useTLSStats(from: string, to: string) {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const q = qs({ ...f.query, from, to })
  return useQuery({
    queryKey: ['stats-tls', orgId, q],
    queryFn: () => api.get<TLSStats>(`${base}/stats/tls${q}`),
    placeholderData: (prev) => prev,
  })
}

const sessionsOf = (s: TLSStats) => s.successful + s.failed

export default function TLSPage() {
  const f = useFilters()
  const stats = useTLSStats(f.from, f.to)
  const prev = useTLSStats(...previousRange(f.from, f.to))
  const s = stats.data

  return (
    <>
      <PageHeader
        title="TLS reports"
        description="Whether senders could deliver mail to your MX hosts over TLS (TLS-RPT)."
        actions={<Filters />}
      />
      {stats.error && <ErrorBox error={stats.error} />}
      {stats.isPending ? (
        <Spinner />
      ) : s && s.reports === 0 && sessionsOf(s) === 0 ? (
        <Card>
          <EmptyState icon={<LockKeyhole className="size-8" />} title="No TLS reports in this period">
            Senders such as Google and Microsoft send TLS reports to the rua= address of the TLS-RPT record at _smtp._tls.&lt;domain&gt;.
            Point it to a mailbox connected on the Sources page; the domain pages say how.
          </EmptyState>
        </Card>
      ) : (
        s && (
          <div className="space-y-4">
            <Kpis s={s} prev={prev.data} />
            <Card>
              <CardHeader title="TLS success rate" description="Share of sessions per day that negotiated TLS as required." />
              <div className="px-5 pb-4">
                <TLSRateChart data={s.timeseries} />
              </div>
            </Card>
            <div className="grid gap-4 lg:grid-cols-2">
              <Breakdown title="Failures by result" head="Result" rows={s.by_result} total={s.failed} label={tlsResultLabel} />
              <Breakdown title="Failures by MX host" head="MX host" rows={s.by_mx} total={s.failed} mono />
            </div>
            <ReportList />
          </div>
        )
      )}
    </>
  )
}

const policySessions = (rows: TLSCount[], key: string) => rows.find((r) => r.key === key)?.sessions ?? 0

function Kpis({ s, prev }: { s: TLSStats; prev?: TLSStats }) {
  const sessions = sessionsOf(s)
  const prevSessions = prev ? sessionsOf(prev) : 0
  const rate = ratio(s.successful, sessions)
  const tone = tlsTone(s.successful, s.failed)
  const sts = policySessions(s.by_policy, 'sts')
  const none = policySessions(s.by_policy, 'no-policy-found')
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <Kpi
        label="Sessions"
        value={fmtCompact(sessions)}
        delta={prevSessions > 0 && <Delta value={(100 * (sessions - prevSessions)) / prevSessions} neutral />}
        caption={`${fmtNumber(s.reports)} ${s.reports === 1 ? 'report' : 'reports'}`}
      />
      <Kpi
        label="TLS success"
        value={sessions ? fmtPercent(s.successful, sessions) : '–'}
        tone={sessions && tone !== 'neutral' && tone !== 'info' ? tone : undefined}
        delta={
          sessions > 0 && prevSessions > 0 && <Delta value={100 * (rate - ratio(prev!.successful, prevSessions))} unit="pt" />
        }
        caption={s.failed ? `${fmtNumber(s.failed)} failed ${s.failed === 1 ? 'session' : 'sessions'}` : 'No failed sessions'}
      />
      <Kpi label="MTA-STS sessions" value={fmtCompact(sts)} caption={sts ? 'Checked against your policy' : 'No MTA-STS policy applied'} />
      <Kpi label="Without policy" value={fmtCompact(none)} caption={none ? 'Opportunistic TLS only' : 'Every session had a policy'} />
    </div>
  )
}

const countCol = columnHelper<TLSCount>()

function Breakdown({
  title,
  head,
  rows,
  total,
  label = (k) => k,
  mono = false,
}: {
  title: string
  head: string
  rows: TLSCount[]
  total: number
  label?: (key: string) => string
  mono?: boolean
}) {
  const columns = useMemo(
    () =>
      countCol.columns([
        countCol.accessor('key', {
          header: head,
          meta: { primary: true },
          cell: (c) => <span className={mono ? 'font-mono text-xs [overflow-wrap:anywhere]' : undefined}>{label(c.getValue())}</span>,
        }),
        countCol.accessor('sessions', { header: 'Sessions', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        countCol.display({
          id: 'share',
          header: 'Share',
          meta: { align: 'end' },
          cell: ({ row: { original: r } }) => <span className="text-ink-2">{fmtPercent(r.sessions, total)}</span>,
        }),
      ]),
    [head, label, mono, total],
  )
  return (
    <Card>
      <CardHeader title={title} />
      {rows.length === 0 ? (
        <p className="border-t border-line px-5 py-6 text-center text-sm text-ink-3">No failures in this period.</p>
      ) : (
        <DataTable label={title} columns={columns} data={rows} rowKey={(r) => r.key} sortable={false} />
      )}
    </Card>
  )
}

const reportCol = columnHelper<TLSReportSummary>()
const noReports: TLSReportSummary[] = []

function ReportList() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const q = qs({ ...f.query, limit: pageSize, offset })
  const reports = useQuery({
    queryKey: ['tls-reports', orgId, q],
    queryFn: () => api.get<Page<TLSReportSummary>>(`${base}/tls-reports${q}`),
    placeholderData: (prev) => prev,
  })
  const columns = useMemo(
    () =>
      reportCol.columns([
        reportCol.accessor('date_begin', {
          header: 'Period',
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/tls/${c.row.original.id}`} className="num font-medium whitespace-nowrap">
              {fmtDate(c.getValue())}
            </Link>
          ),
        }),
        reportCol.accessor('domain', { header: 'Domain' }),
        reportCol.accessor('reporter_org', { header: 'Reporter' }),
        reportCol.accessor('policy_types', {
          header: 'Policies',
          cell: (c) => (
            <span className="flex flex-wrap gap-1">
              {c.getValue().map((p) => (
                <span key={p} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs whitespace-nowrap text-ink-2">
                  {tlsPolicyLabels[p] ?? p}
                </span>
              ))}
            </span>
          ),
        }),
        reportCol.display({
          id: 'sessions',
          header: 'Sessions',
          meta: { align: 'end' },
          cell: ({ row: { original: r } }) => fmtNumber(r.successful + r.failed),
        }),
        reportCol.display({
          id: 'result',
          header: 'Result',
          cell: ({ row: { original: r } }) => {
            const total = r.successful + r.failed
            return total ? (
              <RateBar value={ratio(r.successful, total)} label={r.failed ? `${fmtNumber(r.failed)} failed` : fmtPercent(r.successful, total)} />
            ) : (
              <span className="text-ink-3">No sessions</span>
            )
          },
        }),
      ]),
    [orgId],
  )
  return (
    <Card>
      <CardHeader title="Reports" description={reports.data ? `${fmtNumber(reports.data.total)} in this period.` : undefined} />
      {reports.isPending ? (
        <Spinner />
      ) : reports.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={reports.error} />
        </div>
      ) : (
        <>
          <DataTable
            label="TLS reports"
            columns={columns}
            data={reports.data.items ?? noReports}
            rowKey={(r) => r.id}
            rowHref={(r) => `/o/${orgId}/tls/${r.id}`}
            rowClassName={(r) => (r.failed > 0 ? 'failing' : undefined)}
            sortable={false}
          />
          <Pagination
            offset={offset}
            limit={pageSize}
            total={reports.data.total}
            onChange={(o) => {
              const p = new URLSearchParams(params)
              if (o) p.set('offset', String(o))
              else p.delete('offset')
              setParams(p, { replace: true })
            }}
          />
        </>
      )}
    </Card>
  )
}
