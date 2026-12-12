import type { EChartsCoreOption } from 'echarts/core'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { axisStyle, baseOption, fadedArea, useChartTheme, type ChartTheme } from '../lib/chartTheme'
import { fmtCompact, fmtDay, fmtNumber, fmtRate, ratio } from '../lib/format'
import i18n from '../lib/i18n'
import { useNarrow, type ChartMarker } from '../lib/markers'
import type { TimeseriesPoint } from '../lib/types'
import { dailyRates, metricName, type RateMetric } from '../lib/rates'
import { Chart } from './Chart'

function axes(t: ChartTheme, days: string[], percent = false): EChartsCoreOption {
  const a = axisStyle(t)
  return {
    xAxis: { type: 'category', data: days.map(fmtDay), axisLine: a.axisLine, axisTick: a.axisTick, axisLabel: a.axisLabel },
    yAxis: {
      type: 'value',
      max: percent ? 100 : undefined,
      splitLine: a.splitLine,
      axisLabel: { ...a.axisLabel, formatter: percent ? (v: number) => fmtRate(v, 0) : (v: number) => fmtCompact(v) },
    },
  }
}

/** noLegend hides the legend of a chart whose panel already labels its series. */
const noLegend = { legend: { show: false }, grid: { left: 4, right: 12, top: 12, bottom: 4, containLabel: true } }

export function VolumeChart({
  data,
  legend = true,
  markers = noMarkers,
}: {
  data: TimeseriesPoint[]
  legend?: boolean
  markers?: ChartMarker[]
}) {
  const { t: tr } = useTranslation()
  const t = useChartTheme()
  const narrow = useNarrow()
  const option = useMemo<EChartsCoreOption>(() => {
    const days = data.map((p) => p.day)
    // Every segment is rounded, and a surface-colored border keeps a gap between passed and failed.
    const bar = { type: 'bar', stack: 'total', barMaxWidth: 22, barWidth: '62%' }
    const item = (color: string) => ({ color, borderRadius: 4, borderColor: t.surface, borderWidth: 1.5 })
    return {
      ...baseOption(t),
      ...axes(t, days),
      ...(legend ? {} : noLegend),
      tooltip: {
        ...(baseOption(t).tooltip as object),
        axisPointer: { type: 'shadow', shadowStyle: { color: t.grid, opacity: 0.5 } },
        valueFormatter: (v: number) => fmtNumber(v),
        ...markerTooltip(t, days, markers, (v) => fmtNumber(v as number)),
      },
      series: [
        { ...bar, name: tr('charts.pass'), data: data.map((p) => p.compliant), itemStyle: item(t.bar), markLine: markLine(t, days, markers, narrow) },
        { ...bar, name: tr('charts.fail'), data: data.map((p) => p.messages - p.compliant), itemStyle: item(t.critical) },
      ],
    }
  }, [data, legend, markers, narrow, t, tr])
  return <Chart option={option} label={tr('charts.volumeLabel')} />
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
  brand,
  height,
}: {
  data: TimeseriesPoint[]
  markers?: ChartMarker[]
  previous?: (number | null)[]
  metric?: RateMetric
  /** A color in place of the organization's, as in the preview of the brand color. */
  brand?: string
  height?: number
}) {
  const { t: tr } = useTranslation()
  const theme = useChartTheme()
  const t = useMemo(() => (brand ? { ...theme, brand } : theme), [theme, brand])
  const narrow = useNarrow()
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
      tooltip: {
        ...(baseOption(t).tooltip as object),
        valueFormatter: (v: number | null) => (v == null ? '–' : fmtRate(v)),
        ...markerTooltip(t, days, markers, (v) => (v == null ? '–' : fmtRate(v as number))),
      },
      series: [
        ...(previous
          ? [{ ...line(t.ink3, 1.5), name: tr('charts.previousPeriod'), data: previous, lineStyle: { width: 1.5, color: t.ink3, type: [4, 4] } }]
          : []),
        // Days without data are gaps, not 0%.
        ...(metric
          ? []
          : [
              { ...line(t.ink2, 1.5), name: tr(metricName.dkim), data: dailyRates(data, 'dkim') },
              { ...line(t.ink3, 1.5), name: tr(metricName.spf), data: dailyRates(data, 'spf') },
            ]),
        {
          ...line(t.brand, 2),
          name: tr(metricName[metric ?? 'dmarc']),
          data: dailyRates(data, metric ?? 'dmarc'),
          areaStyle: fadedArea(t.brand),
          markLine: markLine(t, days, markers, narrow),
        },
      ],
    }
  }, [data, markers, narrow, previous, metric, t, tr])
  return (
    <Chart
      option={option}
      height={height}
      label={metric ? tr('charts.rateLabel', { metric: tr(metricName[metric]) }) : tr('charts.ratesLabel')}
    />
  )
}

/** markersByDay groups the markers on the days of a chart. */
function markersByDay(days: string[], markers: ChartMarker[]) {
  const byDay = new Map<string, ChartMarker[]>()
  for (const m of markers) {
    if (days.includes(m.day)) byDay.set(m.day, [...(byDay.get(m.day) ?? []), m])
  }
  return byDay
}

// markLine draws a dashed vertical line on each marked day of the chart, in the brand color for a policy step, with
// the label of the day's event or their count; narrow screens keep only the lines.
function markLine(t: ChartTheme, days: string[], markers: ChartMarker[], narrow: boolean) {
  const byDay = markersByDay(days, markers)
  if (byDay.size === 0) return undefined
  return {
    silent: true,
    symbol: 'none',
    lineStyle: { color: t.ink3, type: [2, 3], width: 1 },
    label: {
      show: !narrow,
      color: t.ink2,
      fontSize: 11,
      position: 'insideEndTop',
      width: 160,
      overflow: 'truncate',
      formatter: (p: { name: string }) => p.name,
    },
    data: [...byDay].map(([day, ms]) => {
      const labels = [...new Set(ms.map((m) => m.label))]
      return {
        xAxis: fmtDay(day),
        name: labels.length === 1 ? labels[0] : i18n.t('charts.marker.count', { count: ms.length }),
        lineStyle: ms.some((m) => m.policy) ? { color: t.brand, width: 1.5, type: 'solid' } : undefined,
      }
    }),
  }
}

const escapeHTML = (s: string) =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)

interface AxisParam {
  dataIndex: number
  axisValueLabel: string
  marker: string
  seriesName: string
  value: unknown
}

// markerTooltip returns a tooltip formatter that adds the events of the hovered day below its values, or nothing
// when no marker falls on the chart's days.
function markerTooltip(t: ChartTheme, days: string[], markers: ChartMarker[], fmt: (v: unknown) => string) {
  const byDay = markersByDay(days, markers)
  if (byDay.size === 0) return {}
  return {
    formatter: (params: AxisParam | AxisParam[]) => {
      const ps = Array.isArray(params) ? params : [params]
      if (!ps.length) return ''
      const rows = ps.map(
        (p) =>
          `<div style="display:flex;justify-content:space-between;gap:16px"><span>${p.marker}${escapeHTML(p.seriesName)}</span><span style="font-weight:600">${escapeHTML(fmt(p.value))}</span></div>`,
      )
      const events = byDay.get(days[ps[0].dataIndex]) ?? []
      const notes = events.length
        ? `<div style="margin-top:6px;padding-top:6px;border-top:1px solid ${t.border};max-width:260px;white-space:normal;font-family:inherit">${events
            .map((e) => `<div style="color:${e.policy ? t.brand : t.ink2}">${escapeHTML(e.detail)}</div>`)
            .join('')}</div>`
        : ''
      return `<div style="margin-bottom:4px;color:${t.ink2}">${escapeHTML(ps[0].axisValueLabel)}</div>${rows.join('')}${notes}`
    },
  }
}

export interface TLSPoint {
  day: string
  successful: number
  failed: number
}

/** TLSRateChart shows the daily share of TLS sessions that succeeded. */
export function TLSRateChart({ data }: { data: TLSPoint[] }) {
  const { t: tr } = useTranslation()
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
      tooltip: { ...(baseOption(t).tooltip as object), valueFormatter: (v: number | null) => (v == null ? '–' : fmtRate(v)) },
      series: [
        {
          type: 'line',
          name: tr('charts.tlsSuccess'),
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
  }, [data, t, tr])
  return <Chart option={option} label={tr('charts.tlsLabel')} />
}
