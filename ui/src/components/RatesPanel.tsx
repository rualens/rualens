import clsx from 'clsx'
import { ArrowRight } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { fmtDecimal, fmtPercent } from '../lib/format'
import { msg, type MessageKey } from '../lib/i18n'
import { dailyRates, pointChange, type RateMetric } from '../lib/rates'
import type { StatsSummary, TimeseriesPoint } from '../lib/types'
import type { ChartMarker } from '../lib/markers'
import { RatesChart } from './StatsCharts'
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
const metricLabel: Record<RateMetric, MessageKey> = {
  dmarc: msg('rates.dmarc'),
  dkim: msg('rates.dkim'),
  spf: msg('rates.spf'),
}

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
  const { t } = useTranslation()
  const [metric, setMetric] = useState<RateMetric>('dmarc')
  const count = metricCounts[metric]
  const points = pointChange(count(s), s.messages, prev && count(prev), prev?.messages)
  const previous = useMemo(
    () => (previousSeries ? dailyRates(previousSeries, metric) : undefined),
    [previousSeries, metric],
  )
  const name = t(metricLabel[metric])
  const summary =
    points === undefined
      ? t('rates.overPeriod', { metric: name })
      : Math.abs(points) < 0.05
        ? t('rates.unchanged', { metric: name })
        : points > 0
          ? t('rates.above', { metric: name, points: fmtDecimal(Math.abs(points)) })
          : t('rates.below', { metric: name, points: fmtDecimal(Math.abs(points)) })
  return (
    <Card>
      <CardHeader
        title={t('rates.title')}
        description={description ? `${summary} ${description}` : summary}
        actions={
          <Segmented
            label={t('rates.rate')}
            value={metric}
            onChange={setMetric}
            options={[
              { value: 'dmarc', label: t('charts.dmarc') },
              { value: 'dkim', label: t('forensic.authFailure.dkim') },
              { value: 'spf', label: t('forensic.authFailure.spf') },
            ]}
          />
        }
      />
      <div className="px-5 pb-4">
        <div className="flex gap-6">
          <Figure
            label={t('rates.thisPeriod')}
            dot="bg-brand"
            value={fmtPercent(count(s), s.messages)}
            extra={points !== undefined && <Delta value={points} unit="pt" />}
          />
          {prev && prev.messages > 0 && (
            <Figure label={t('rates.previousDays', { days })} dot="bg-ink-3" value={<span className="text-ink-3">{fmtPercent(count(prev), prev.messages)}</span>} />
          )}
        </div>
        <div className="mt-3">
          {series ? <RatesChart data={series} metric={metric} previous={previous} markers={markers} /> : <Spinner />}
        </div>
      </div>
    </Card>
  )
}

