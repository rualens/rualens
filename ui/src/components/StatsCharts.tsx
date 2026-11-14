import type { EChartsCoreOption } from 'echarts/core'
import { useMemo } from 'react'

import { baseOption, useChartTheme, type ChartTheme } from '../lib/chartTheme'
import { fmtCompact, fmtNumber, ratio } from '../lib/format'
import type { TimeseriesPoint } from '../lib/types'
import { Chart } from './Chart'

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

export function VolumeChart({ data }: { data: TimeseriesPoint[] }) {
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

/** ChartMarker marks an event, such as a DNS change, on a day of a chart. */
export interface ChartMarker {
  day: string
  label: string
}

const noMarkers: ChartMarker[] = []

export function RatesChart({ data, markers = noMarkers }: { data: TimeseriesPoint[]; markers?: ChartMarker[] }) {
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
        { ...line, name: 'DMARC', data: rate((p) => p.compliant), markLine: markLine(t, days, markers) },
        { ...line, name: 'DKIM aligned', data: rate((p) => p.dkim_aligned) },
        { ...line, name: 'SPF aligned', data: rate((p) => p.spf_aligned) },
      ],
    }
  }, [data, markers, t])
  return <Chart option={option} label="Line chart of daily DMARC, DKIM and SPF pass rates" />
}

// markLine draws a dashed vertical line on each marked day of the chart,
// with the labels of the day's events.
function markLine(t: ChartTheme, days: string[], markers: ChartMarker[]) {
  const byDay = new Map<string, string[]>()
  for (const m of markers) {
    if (days.includes(m.day)) byDay.set(m.day, [...(byDay.get(m.day) ?? []), m.label])
  }
  if (byDay.size === 0) return undefined
  return {
    silent: true,
    symbol: 'none',
    lineStyle: { color: t.ink3, type: 'dashed', width: 1 },
    label: { color: t.ink3, fontSize: 11, position: 'insideEndTop', formatter: (p: { name: string }) => p.name },
    data: [...byDay].map(([day, labels]) => ({ xAxis: shortDay(day), name: [...new Set(labels)].join(', ') })),
  }
}

export interface TLSPoint {
  day: string
  successful: number
  failed: number
}

/** TLSRateChart shows the daily share of TLS sessions that succeeded. */
export function TLSRateChart({ data }: { data: TLSPoint[] }) {
  const t = useChartTheme()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    // Days without reports are gaps, not 0%.
    const rates = data.map((p) =>
      p.successful + p.failed ? Math.round(ratio(p.successful, p.successful + p.failed) * 1000) / 10 : null,
    )
    const lowest = Math.min(100, ...rates.filter((r): r is number => r !== null))
    const base = axes(t, days, true)
    return {
      ...baseOption(t),
      ...base,
      // Rates near 100% would draw a flat line on a full axis.
      yAxis: { ...(base.yAxis as object), min: Math.max(0, Math.floor((lowest - 5) / 10) * 10) },
      color: t.series,
      tooltip: { ...(baseOption(t).tooltip as object), valueFormatter: (v: number | null) => (v == null ? '–' : `${v}%`) },
      series: [
        { type: 'line', name: 'TLS success', data: rates, showSymbol: false, symbolSize: 8, connectNulls: false, lineStyle: { width: 2 } },
      ],
    }
  }, [data, t])
  return <Chart option={option} label="Line chart of the daily share of successful TLS sessions" />
}
