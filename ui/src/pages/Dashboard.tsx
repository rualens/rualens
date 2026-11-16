import { useQuery } from '@tanstack/react-query'
import { BarChart3 } from 'lucide-react'
import { useState } from 'react'
import { Link, useLocation } from 'react-router'

import { FailureBreakdown } from '../components/FailureBreakdown'
import { Filters } from '../components/Filters'
import { RatesChart, VolumeChart } from '../components/StatsCharts'
import { Button, Card, CardHeader, EmptyState, ErrorBox, PageHeader, RateBar, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtCompact, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import type { DomainStat, Page, SourceStat, StatsSummary, TimeseriesPoint } from '../lib/types'

export default function DashboardPage() {
  const { orgId, base, canAdmin } = useOrg()
  const f = useFilters()
  const importDialog = useDialogParam('import')
  const q = qs(f.query)
  const location = useLocation()

  const summary = useQuery({
    queryKey: ['stats-summary', orgId, q],
    queryFn: () => api.get<StatsSummary>(`${base}/stats/summary${q}`),
  })
  const series = useQuery({
    queryKey: ['stats-timeseries', orgId, q],
    queryFn: () => api.get<TimeseriesPoint[]>(`${base}/stats/timeseries${q}`),
  })

  return (
    <>
      <PageHeader title="Dashboard" description="DMARC compliance across all reporting receivers." actions={<Filters />} />
      {summary.error && <ErrorBox error={summary.error} />}
      {summary.isPending ? (
        <Spinner />
      ) : summary.data && summary.data.messages === 0 ? (
        <Card>
          <EmptyState icon={<BarChart3 className="size-8" />} title="No report data in this period">
            Reports appear here once a source collects them, or after you import report files.
            {canAdmin && (
              <div className="mt-4 flex justify-center gap-2">
                <Link to={`/o/${orgId}/sources`}>
                  <Button variant="primary">Add a source</Button>
                </Link>
                <Button onClick={() => importDialog.open()}>Import reports</Button>
              </div>
            )}
          </EmptyState>
        </Card>
      ) : (
        summary.data && (
          <div className="space-y-5">
            <StatTiles s={summary.data} />
            <div className="grid gap-5 xl:grid-cols-2">
              <Card>
                <CardHeader title="Message volume" description="Messages per day by DMARC result" />
                <div className="p-4">
                  {series.data ? <VolumeChart data={series.data} /> : <Spinner />}
                </div>
              </Card>
              <Card>
                <CardHeader title="Pass rates" description="Share of messages passing, per day" />
                <div className="p-4">
                  {series.data ? <RatesChart data={series.data} /> : <Spinner />}
                </div>
              </Card>
            </div>
            <FailureBreakdown failures={summary.data.failures} sendersLink={`/o/${orgId}/senders${location.search}`} />
            <TopSources />
            <DomainBreakdown />
          </div>
        )
      )}
    </>
  )
}

function StatTiles({ s }: { s: StatsSummary }) {
  const tiles = [
    { label: 'Messages', value: fmtCompact(s.messages), sub: `${fmtNumber(s.reports)} reports · ${fmtNumber(s.reporters)} receivers` },
    { label: 'DMARC pass', value: fmtPercent(s.compliant, s.messages), sub: `${fmtCompact(s.messages - s.compliant)} failing` },
    { label: 'DKIM aligned', value: fmtPercent(s.dkim_aligned, s.messages), sub: `${fmtCompact(s.dkim_aligned)} messages` },
    { label: 'SPF aligned', value: fmtPercent(s.spf_aligned, s.messages), sub: `${fmtCompact(s.spf_aligned)} messages` },
    {
      label: 'Quarantined / rejected',
      value: `${fmtCompact(s.quarantined)} / ${fmtCompact(s.rejected)}`,
      sub: `${fmtNumber(s.forensic)} failure reports`,
    },
    { label: 'Sending sources', value: fmtNumber(s.sources), sub: 'distinct IP addresses' },
  ]
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
      {tiles.map((t) => (
        <Card key={t.label} className="px-4 py-3">
          <p className="text-xs text-ink-3">{t.label}</p>
          <p className="tabular mt-1 text-2xl font-semibold tracking-tight">{t.value}</p>
          <p className="mt-0.5 truncate text-xs text-ink-3" title={t.sub}>
            {t.sub}
          </p>
        </Card>
      ))}
    </div>
  )
}

function TopSources() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [limit, setLimit] = useState(10)
  const q = qs({ ...f.query, limit })
  const sources = useQuery({
    queryKey: ['stats-sources', orgId, q],
    queryFn: () => api.get<Page<SourceStat>>(`${base}/stats/sources${q}`),
  })
  return (
    <Card>
      <CardHeader title="Top sending sources" description="IP addresses sending mail as your domains" />
      {sources.error && <div className="p-4"><ErrorBox error={sources.error} /></div>}
      {sources.isPending ? (
        <Spinner />
      ) : (
        <>
          <Table>
            <thead>
              <tr>
                <Th>Source</Th>
                <Th>Network</Th>
                <Th className="text-right">Messages</Th>
                <Th>DMARC pass</Th>
                <Th className="text-right">DKIM</Th>
                <Th className="text-right">SPF</Th>
              </tr>
            </thead>
            <tbody>
              {sources.data?.items.map((s) => (
                <tr key={s.ip}>
                  <Td>
                    <div className="font-mono text-xs">{s.ip}</div>
                    <div className="max-w-64 truncate text-xs text-ink-3" title={s.ptr}>
                      {s.ptr || 'no reverse DNS'}
                    </div>
                  </Td>
                  <Td className="text-xs text-ink-2">
                    {s.provider_name && <div className="font-medium text-ink">{s.provider_name}</div>}
                    {s.as_org ? `${s.as_org} (AS${s.asn})` : !s.provider_name && '–'}
                    {s.country && <span className="ml-1 text-ink-3">· {s.country}</span>}
                  </Td>
                  <Td className="tabular text-right">{fmtNumber(s.messages)}</Td>
                  <Td>
                    <RateBar value={ratio(s.compliant, s.messages)} label={fmtPercent(s.compliant, s.messages)} />
                  </Td>
                  <Td className="tabular text-right text-ink-2">{fmtPercent(s.dkim_aligned, s.messages, 0)}</Td>
                  <Td className="tabular text-right text-ink-2">{fmtPercent(s.spf_aligned, s.messages, 0)}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
          {sources.data && sources.data.total > limit && (
            <div className="px-4 py-3">
              <Button size="sm" onClick={() => setLimit(limit + 25)}>
                Show more ({fmtNumber(sources.data.total - limit)} remaining)
              </Button>
            </div>
          )}
        </>
      )}
    </Card>
  )
}

function DomainBreakdown() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const q = qs(f.query)
  const domains = useQuery({
    queryKey: ['stats-domains', orgId, q],
    queryFn: () => api.get<DomainStat[]>(`${base}/stats/domains${q}`),
  })
  if (!domains.data || domains.data.length < 2) return null
  return (
    <Card>
      <CardHeader title="Domains" description="Compliance per domain in the selected period" />
      <Table>
        <thead>
          <tr>
            <Th>Domain</Th>
            <Th className="text-right">Messages</Th>
            <Th>DMARC pass</Th>
            <Th className="text-right">Rejected</Th>
            <Th className="text-right">Sources</Th>
          </tr>
        </thead>
        <tbody>
          {domains.data.map((d) => (
            <tr key={d.domain_id}>
              <Td>
                <button className="font-medium hover:underline" onClick={() => f.update({ domain: d.domain_id })}>
                  {d.domain}
                </button>
              </Td>
              <Td className="tabular text-right">{fmtNumber(d.messages)}</Td>
              <Td>
                <RateBar value={ratio(d.compliant, d.messages)} label={fmtPercent(d.compliant, d.messages)} />
              </Td>
              <Td className="tabular text-right text-ink-2">{fmtNumber(d.rejected)}</Td>
              <Td className="tabular text-right text-ink-2">{fmtNumber(d.sources)}</Td>
            </tr>
          ))}
        </tbody>
      </Table>
    </Card>
  )
}
