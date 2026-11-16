import { ratio } from './format'
import type { TimeseriesPoint } from './types'
import { msg, type MessageKey } from './i18n'

/** A daily rate a chart can show. */
export type RateMetric = 'dmarc' | 'dkim' | 'spf'

const metricCount: Record<RateMetric, (p: TimeseriesPoint) => number> = {
  dmarc: (p) => p.compliant,
  dkim: (p) => p.dkim_aligned,
  spf: (p) => p.spf_aligned,
}
export const metricName: Record<RateMetric, MessageKey> = {
  dmarc: msg('charts.dmarc'),
  dkim: msg('charts.dkimAligned'),
  spf: msg('charts.spfAligned'),
}

/** dailyRates returns the daily rate of a metric in percent; days without data are null. */
export const dailyRates = (data: TimeseriesPoint[], metric: RateMetric) =>
  data.map((p) => (p.messages ? Math.round(ratio(metricCount[metric](p), p.messages) * 1000) / 10 : null))

/** Change in percent between two counts, undefined without a base. */
export const change = (cur: number, prev: number | undefined) => (prev ? ((cur - prev) / prev) * 100 : undefined)
/** Change in points between two rates, undefined when either period is empty. */
export const pointChange = (part: number, total: number, prevPart?: number, prevTotal?: number) =>
  total && prevTotal ? (ratio(part, total) - ratio(prevPart ?? 0, prevTotal)) * 100 : undefined
