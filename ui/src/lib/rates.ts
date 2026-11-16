import { ratio } from './format'
import type { TimeseriesPoint } from './types'

/** A daily rate a chart can show. */
export type RateMetric = 'dmarc' | 'dkim' | 'spf'

const metricCount: Record<RateMetric, (p: TimeseriesPoint) => number> = {
  dmarc: (p) => p.compliant,
  dkim: (p) => p.dkim_aligned,
  spf: (p) => p.spf_aligned,
}
export const metricName: Record<RateMetric, string> = { dmarc: 'DMARC', dkim: 'DKIM aligned', spf: 'SPF aligned' }

/** dailyRates returns the daily rate of a metric in percent; days without data are null. */
export const dailyRates = (data: TimeseriesPoint[], metric: RateMetric) =>
  data.map((p) => (p.messages ? Math.round(ratio(metricCount[metric](p), p.messages) * 1000) / 10 : null))
