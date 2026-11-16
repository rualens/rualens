import type { EChartsCoreOption } from 'echarts/core'
import { useMemo } from 'react'

import { axisStyle, baseOption, fadedArea, useChartTheme, type ChartTheme } from '../lib/chartTheme'
import { fmtCompact, fmtNumber, ratio } from '../lib/format'
import type { TimeseriesPoint } from '../lib/types'
import { dailyRates, metricName, type RateMetric } from '../lib/rates'
import { Chart } from './Chart'

const shortDay = (day: string) =>
  new Date(`${day}T00:00:00Z`).toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' })

function axes(t: ChartTheme, days: string[], percent = false): EChartsCoreOption {
  const a = axisStyle(t)
  return {
    xAxis: { type: 'category', data: days.map(shortDay), axisLine: a.axisLine, axisTick: a.axisTick, axisLabel: a.axisLabel },
    yAxis: {
      type: 'value',
      max: percent ? 100 : undefined,
      splitLine: a.splitLine,
      axisLabel: { ...a.axisLabel, formatter: percent ? '{value}%' : (v: number) => fmtCompact(v) },
    },
  }
}

/** noLegend hides the legend of a chart whose panel already labels its series. */
const noLegend = { legend: { show: false }, grid: { left: 4, right: 12, top: 12, bottom: 4, containLabel: true } }

export function VolumeChart({ data, legend = true }: { data: TimeseriesPoint[]; legend?: boolean }) {
  const t = useChartTheme()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    // Every segment is rounded, and a surface-colored border keeps a gap between passed and failed.
    const bar = { type: 'bar', stack: 'total', barMaxWidth: 22, barWidth: '62%' }
    const item = (color: string) => ({ color, borderRadius: 4, borderColor: t.surface, borderWidth: 1.5 })
    return {
      ...baseOption(t),
      ...axes(t, days),
      ...(legend ? {} : noLegend),
      tooltip: { ...(baseOption(t).tooltip as object), axisPointer: { type: 'shadow', shadowStyle: { color: t.grid, opacity: 0.5 } }, valueFormatter: (v: number) => fmtNumber(v) },
      series: [
        { ...bar, name: 'Pass', data: data.map((p) => p.compliant), itemStyle: item(t.bar) },
        { ...bar, name: 'Fail', data: data.map((p) => p.messages - p.compliant), itemStyle: item(t.critical) },
      ],
    }
  }, [data, legend, t])
  return <Chart option={option} label="Stacked bar chart of daily messages passing and failing DMARC" />
}

/** ChartMarker marks an event, such as a DNS change, on a day of a chart. */
export interface ChartMarker {
  day: string
  label: string
}

const noMarkers: ChartMarker[] = []

/**
 * RatesChart shows the daily DMARC pass rate in the brand color with a faded area,
 * DKIM and SPF alignment as thinner neutral lines, and the previous period dashed when given.
 * With a metric, it shows only that rate in the brand color.
 */
export function RatesChart({
  data,
  markers = noMarkers,
  previous,
  metric,
}: {
  data: TimeseriesPoint[]
  markers?: ChartMarker[]
  previous?: (number | null)[]
  metric?: RateMetric
}) {
  const t = useChartTheme()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    const line = (color: string, width: number) => ({
      type: 'line',
      showSymbol: false,
      symbolSize: 7,
      smooth: 0.25,
      connectNulls: false,
      lineStyle: { width, color },
      itemStyle: { color },
    })
    return {
      ...baseOption(t),
      ...axes(t, days, true),
      // With one metric, the panel labels the series.
      ...(metric ? noLegend : {}),
      tooltip: { ...(baseOption(t).tooltip as object), valueFormatter: (v: number | null) => (v == null ? '–' : `${v}%`) },
      series: [
        ...(previous
          ? [{ ...line(t.ink3, 1.5), name: 'Previous period', data: previous, lineStyle: { width: 1.5, color: t.ink3, type: [4, 4] } }]
          : []),
        // Days without data are gaps, not 0%.
        ...(metric
          ? []
          : [
              { ...line(t.ink2, 1.5), name: 'DKIM aligned', data: dailyRates(data, 'dkim') },
              { ...line(t.ink3, 1.5), name: 'SPF aligned', data: dailyRates(data, 'spf') },
            ]),
        {
          ...line(t.brand, 2),
          name: metricName[metric ?? 'dmarc'],
          data: dailyRates(data, metric ?? 'dmarc'),
          areaStyle: fadedArea(t.brand),
          markLine: markLine(t, days, markers),
        },
      ],
    }
  }, [data, markers, previous, metric, t])
  return (
    <Chart
      option={option}
      label={metric ? `Line chart of the daily ${metricName[metric]} rate` : 'Line chart of daily DMARC, DKIM and SPF pass rates'}
    />
  )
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
    lineStyle: { color: t.ink3, type: [2, 3], width: 1 },
    label: { color: t.ink2, fontSize: 11, position: 'insideEndTop', formatter: (p: { name: string }) => p.name },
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
      tooltip: { ...(baseOption(t).tooltip as object), valueFormatter: (v: number | null) => (v == null ? '–' : `${v}%`) },
      series: [
        {
          type: 'line',
          name: 'TLS success',
          data: rates,
          showSymbol: false,
          symbolSize: 7,
          smooth: 0.25,
          connectNulls: false,
          lineStyle: { width: 2, color: t.brand },
          itemStyle: { color: t.brand },
          areaStyle: fadedArea(t.brand),
        },
      ],
    }
  }, [data, t])
  return <Chart option={option} label="Line chart of the daily share of successful TLS sessions" />
}
