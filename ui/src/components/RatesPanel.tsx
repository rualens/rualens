import clsx from 'clsx'
import { ArrowRight } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router'

import { fmtPercent } from '../lib/format'
import { dailyRates, pointChange, type RateMetric } from '../lib/rates'
import type { StatsSummary, TimeseriesPoint } from '../lib/types'
import { RatesChart, type ChartMarker } from './StatsCharts'
import { Card, CardHeader, Delta, Segmented, Spinner } from './ui'

/** TextLink is a small underlined link with an arrow, for card headers. */
export function TextLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link
      to={to}
      className="inline-flex items-center gap-1 text-xs font-medium whitespace-nowrap text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
    >
      {children} <ArrowRight className="size-3.5" aria-hidden />
    </Link>
  )
}

/** Figure is a headline number of a chart panel, with a legend dot. */
export function Figure({ label, dot, value, extra }: { label: string; dot?: string; value: ReactNode; extra?: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-1.5 text-xs text-ink-3">
        {dot && <span className={clsx('size-2 rounded-full', dot)} aria-hidden />}
        {label}
      </div>
      <div className="mt-0.5 flex items-center gap-2">
        <span className="num text-[22px] leading-tight font-medium">{value}</span>
        {extra}
      </div>
    </div>
  )
}

const metricCounts: Record<RateMetric, (s: StatsSummary) => number> = {
  dmarc: (s) => s.compliant,
  dkim: (s) => s.dkim_aligned,
  spf: (s) => s.spf_aligned,
}
const metricLabel: Record<RateMetric, string> = { dmarc: 'DMARC pass rate', dkim: 'DKIM alignment', spf: 'SPF alignment' }

/**
 * RatesPanel charts the DMARC pass rate, or DKIM or SPF alignment, per day against the previous period, with the
 * period's figure and its change in the header. markers are dashed lines, such as DNS changes.
 */
export function RatesPanel({
  summary: s,
  previous: prev,
  series,
  previousSeries,
  days,
  markers,
  description,
}: {
  summary: StatsSummary
  previous?: StatsSummary
  series?: TimeseriesPoint[]
  previousSeries?: TimeseriesPoint[]
  days: number
  markers?: ChartMarker[]
  /** Added to the summary line, e.g. what the markers mean. */
  description?: string
}) {
  const [metric, setMetric] = useState<RateMetric>('dmarc')
  const count = metricCounts[metric]
  const points = pointChange(count(s), s.messages, prev && count(prev), prev?.messages)
  const previous = useMemo(
    () => (previousSeries ? dailyRates(previousSeries, metric) : undefined),
    [previousSeries, metric],
  )
  const summary =
    points === undefined
      ? `${metricLabel[metric]} over the period, per day.`
      : Math.abs(points) < 0.05
        ? `${metricLabel[metric]} is unchanged from the previous period.`
        : `${metricLabel[metric]} is ${Math.abs(points).toFixed(1)} points ${points > 0 ? 'above' : 'below'} the previous period.`
  return (
    <Card>
      <CardHeader
        title="Pass rates"
        description={description ? `${summary} ${description}` : summary}
        actions={
          <Segmented
            label="Rate"
            value={metric}
            onChange={setMetric}
            options={[
              { value: 'dmarc', label: 'DMARC' },
              { value: 'dkim', label: 'DKIM' },
              { value: 'spf', label: 'SPF' },
            ]}
          />
        }
      />
      <div className="px-5 pb-4">
        <div className="flex gap-6">
          <Figure
            label="This period"
            dot="bg-brand"
            value={fmtPercent(count(s), s.messages)}
            extra={points !== undefined && <Delta value={points} unit="pt" />}
          />
          {prev && prev.messages > 0 && (
            <Figure label={`Previous ${days} days`} dot="bg-ink-3" value={<span className="text-ink-3">{fmtPercent(count(prev), prev.messages)}</span>} />
          )}
        </div>
        <div className="mt-3">
          {series ? <RatesChart data={series} metric={metric} previous={previous} markers={markers} /> : <Spinner />}
        </div>
      </div>
    </Card>
  )
}

