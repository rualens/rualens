import { useQuery } from '@tanstack/react-query'
import type { EChartsCoreOption } from 'echarts/core'
import { BarChart3 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'

import { Chart } from '../components/Chart'
import { Filters } from '../components/Filters'
import { Button, Card, CardHeader, EmptyState, ErrorBox, PageHeader, RateBar, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtCompact, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { baseOption, useChartTheme, type ChartTheme } from '../lib/chartTheme'
import { useFilters, useOrg } from '../lib/hooks'
import type { DomainStat, Page, SourceStat, StatsSummary, TimeseriesPoint } from '../lib/types'

export default function DashboardPage() {
  const { orgId, base, canAdmin } = useOrg()
  const f = useFilters()
  const q = qs(f.query)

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
            Reports appear here once a source collects them, or after you upload report files.
            {canAdmin && (
              <div className="mt-4 flex justify-center gap-2">
                <Link to={`/o/${orgId}/sources`}>
                  <Button variant="primary">Add a source</Button>
                </Link>
                <Link to={`/o/${orgId}/upload`}>
                  <Button>Upload reports</Button>
                </Link>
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

const shortDay = (day: string) =>
  new Date(`${day}T00:00:00Z`).toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' })

function axes(t: ChartTheme, days: string[], percent = false): EChartsCoreOption {
  return {
    xAxis: {
      type: 'category',
      data: days.map(shortDay),
      axisLine: { lineStyle: { color: t.border } },
      axisTick: { show: false },
      axisLabel: { color: t.ink3, hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      max: percent ? 100 : undefined,
      splitLine: { lineStyle: { color: t.grid } },
      axisLabel: {
        color: t.ink3,
        formatter: percent ? '{value}%' : (v: number) => fmtCompact(v),
      },
    },
  }
}

function VolumeChart({ data }: { data: TimeseriesPoint[] }) {
  const t = useChartTheme()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    // A surface-colored border keeps a gap between stacked segments.
    const bar = { type: 'bar', stack: 'total', barMaxWidth: 24, itemStyle: { borderColor: t.surface, borderWidth: 1 } }
    return {
      ...baseOption(t),
      ...axes(t, days),
      color: [t.series[0], t.series[1]],
      tooltip: { ...(baseOption(t).tooltip as object), axisPointer: { type: 'shadow' }, valueFormatter: (v: number) => fmtNumber(v) },
      series: [
        { ...bar, name: 'Pass', data: data.map((p) => p.compliant) },
        {
          ...bar,
          name: 'Fail',
          data: data.map((p) => p.messages - p.compliant),
          itemStyle: { ...bar.itemStyle, borderRadius: [4, 4, 0, 0] },
        },
      ],
    }
  }, [data, t])
  return <Chart option={option} label="Stacked bar chart of daily messages passing and failing DMARC" />
}

function RatesChart({ data }: { data: TimeseriesPoint[] }) {
  const t = useChartTheme()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    // Days without data are gaps, not 0%.
    const rate = (f: (p: TimeseriesPoint) => number) =>
      data.map((p) => (p.messages ? Math.round(ratio(f(p), p.messages) * 1000) / 10 : null))
    const line = { type: 'line', showSymbol: false, symbolSize: 8, connectNulls: false, lineStyle: { width: 2 } }
    return {
      ...baseOption(t),
      ...axes(t, days, true),
      color: t.series,
      tooltip: { ...(baseOption(t).tooltip as object), valueFormatter: (v: number | null) => (v == null ? '–' : `${v}%`) },
      series: [
        { ...line, name: 'DMARC', data: rate((p) => p.compliant) },
        { ...line, name: 'DKIM aligned', data: rate((p) => p.dkim_aligned) },
        { ...line, name: 'SPF aligned', data: rate((p) => p.spf_aligned) },
      ],
    }
  }, [data, t])
  return <Chart option={option} label="Line chart of daily DMARC, DKIM and SPF pass rates" />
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
                    {s.as_org ? `${s.as_org} (AS${s.asn})` : '–'}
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
