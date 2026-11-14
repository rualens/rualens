import { useQuery } from '@tanstack/react-query'
import { LockKeyhole } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'

import { Filters } from '../components/Filters'
import { TLSRateChart } from '../components/StatsCharts'
import { Badge, Card, CardHeader, EmptyState, ErrorBox, PageHeader, Pagination, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtCompact, fmtDate, fmtNumber, fmtPercent } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { tlsPolicyLabels, tlsResultLabel, tlsTone } from '../lib/tls'
import type { Page, TLSCount, TLSReportSummary, TLSStats } from '../lib/types'

const pageSize = 50

export default function TLSPage() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const q = qs(f.query)
  const stats = useQuery({
    queryKey: ['stats-tls', orgId, q],
    queryFn: () => api.get<TLSStats>(`${base}/stats/tls${q}`),
    placeholderData: (prev) => prev,
  })
  const s = stats.data
  const sessions = s ? s.successful + s.failed : 0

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
      ) : s && s.reports === 0 && sessions === 0 ? (
        <Card>
          <EmptyState icon={<LockKeyhole className="size-8" />} title="No TLS reports in this period">
            Senders such as Google and Microsoft send TLS reports to the rua= address of the TLS-RPT record at
            _smtp._tls.&lt;domain&gt;. Point it to a mailbox connected on the Sources page; the domain pages say how.
          </EmptyState>
        </Card>
      ) : (
        s && (
          <div className="space-y-5">
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              <Tile label="Sessions" value={fmtCompact(sessions)} sub={`${fmtNumber(s.reports)} reports`} />
              <Tile
                label="TLS success"
                value={sessions ? fmtPercent(s.successful, sessions) : '–'}
                sub={
                  <Badge tone={tlsTone(s.successful, s.failed)}>
                    {s.failed ? `${fmtCompact(s.failed)} failed` : 'no failures'}
                  </Badge>
                }
              />
              <Tile label="MTA-STS sessions" value={fmtCompact(policySessions(s.by_policy, 'sts'))} sub="checked against your policy" />
              <Tile
                label="Without policy"
                value={fmtCompact(policySessions(s.by_policy, 'no-policy-found'))}
                sub="TLS was not required"
              />
            </div>
            <Card>
              <CardHeader title="TLS success rate" description="Share of sessions per day that negotiated TLS as required" />
              <div className="p-4">
                <TLSRateChart data={s.timeseries} />
              </div>
            </Card>
            <div className="grid gap-5 lg:grid-cols-2">
              <Breakdown
                title="Failures by result"
                head="Result"
                rows={s.by_result}
                total={s.failed}
                label={tlsResultLabel}
              />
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

function Tile({ label, value, sub }: { label: string; value: string; sub: ReactNode }) {
  return (
    <Card className="px-4 py-3">
      <p className="text-xs text-ink-3">{label}</p>
      <p className="tabular mt-1 text-2xl font-semibold tracking-tight">{value}</p>
      <div className="mt-0.5 truncate text-xs text-ink-3">{sub}</div>
    </Card>
  )
}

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
  return (
    <Card>
      <CardHeader title={title} />
      {rows.length === 0 ? (
        <p className="px-4 py-6 text-center text-sm text-ink-3">No failures in this period.</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{head}</Th>
              <Th className="text-right">Sessions</Th>
              <Th className="text-right">Share</Th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.key}>
                <Td className={mono ? 'font-mono text-xs break-all' : undefined}>{label(r.key)}</Td>
                <Td className="tabular text-right">{fmtNumber(r.sessions)}</Td>
                <Td className="tabular text-right text-ink-2">{fmtPercent(r.sessions, total)}</Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </Card>
  )
}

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
  return (
    <Card>
      <CardHeader title="Reports" description={reports.data ? `${fmtNumber(reports.data.total)} in this period` : undefined} />
      {reports.isPending ? (
        <Spinner />
      ) : reports.error ? (
        <div className="p-4">
          <ErrorBox error={reports.error} />
        </div>
      ) : (
        <>
          <Table>
            <thead>
              <tr>
                <Th>Period</Th>
                <Th>Domain</Th>
                <Th>Reporter</Th>
                <Th>Policies</Th>
                <Th className="text-right">Sessions</Th>
                <Th>Result</Th>
              </tr>
            </thead>
            <tbody>
              {reports.data.items.map((r) => (
                <tr key={r.id} className="hover:bg-surface-2">
                  <Td className="whitespace-nowrap">
                    <Link to={`/o/${orgId}/tls/${r.id}`} className="font-medium hover:underline">
                      {fmtDate(r.date_begin)}
                    </Link>
                  </Td>
                  <Td>{r.domain}</Td>
                  <Td>{r.reporter_org}</Td>
                  <Td className="whitespace-nowrap text-ink-2">{r.policy_types.map((p) => tlsPolicyLabels[p] ?? p).join(', ')}</Td>
                  <Td className="tabular text-right">{fmtNumber(r.successful + r.failed)}</Td>
                  <Td>
                    <Badge tone={tlsTone(r.successful, r.failed)}>
                      {r.failed ? `${fmtNumber(r.failed)} failed` : 'all succeeded'}
                    </Badge>
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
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
