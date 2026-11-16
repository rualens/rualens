import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { BarChart3, Check, CircleCheck, Info, MailX, ShieldAlert, TrendingDown, type LucideIcon } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation } from 'react-router'

import { FailureBreakdown } from '../components/FailureBreakdown'
import { Filters } from '../components/Filters'
import { Figure, RatesPanel, TextLink } from '../components/RatesPanel'
import { VolumeChart } from '../components/StatsCharts'
import { TopSenders } from '../components/TopSenders'
import { Badge, Button, Card, CardHeader, Delta, EmptyState, ErrorBox, Kpi, PageHeader, RateBar, Spinner } from '../components/ui'
import { ButtonBase } from '../components/ui/button'
import { api, qs } from '../lib/api'
import { attentionItems, staleDays, type AttentionItem, type AttentionKind } from '../lib/attention'
import { periodDays, previousRange } from '../lib/filters'
import { fmtNumber, fmtPercent, fmtRate, fmtRelative, meterTone, ratio } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import { change, pointChange } from '../lib/rates'
import type { Domain, DomainStat, Sender, Source, StatsSummary, TimeseriesPoint } from '../lib/types'

/** The statistics of a period and of the one before it, for deltas. */
function usePeriodStats() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [prevFrom, prevTo] = previousRange(f.from, f.to)
  const q = qs(f.query)
  const pq = qs({ ...f.query, from: prevFrom, to: prevTo })
  const get = <T,>(key: string, path: string, query: string) => ({
    queryKey: [key, orgId, query],
    queryFn: () => api.get<T>(`${base}${path}${query}`),
  })
  return {
    q,
    days: periodDays(f.from, f.to),
    summary: useQuery(get<StatsSummary>('stats-summary', '/stats/summary', q)),
    previous: useQuery(get<StatsSummary>('stats-summary', '/stats/summary', pq)),
    series: useQuery(get<TimeseriesPoint[]>('stats-timeseries', '/stats/timeseries', q)),
    previousSeries: useQuery(get<TimeseriesPoint[]>('stats-timeseries', '/stats/timeseries', pq)),
    domains: useQuery(get<DomainStat[]>('stats-domains', '/stats/domains', q)),
    previousDomains: useQuery(get<DomainStat[]>('stats-domains', '/stats/domains', pq)),
    senders: useQuery(get<Sender[]>('senders', '/senders', q)),
  }
}

type PeriodStats = ReturnType<typeof usePeriodStats>

export default function DashboardPage() {
  const { t } = useTranslation()
  const f = useFilters()
  const stats = usePeriodStats()
  const location = useLocation()
  const { orgId } = useOrg()
  const summary = stats.summary.data

  return (
    <>
      <PageHeader title={t('nav.dashboard')} description={t('dashboard.description')} actions={<Filters />} />
      {stats.summary.error && <ErrorBox error={stats.summary.error} />}
      {stats.summary.isPending ? (
        <Spinner />
      ) : summary && summary.messages === 0 ? (
        <EmptyDashboard />
      ) : (
        summary && (
          <div className="space-y-4">
            <NeedsAttention stats={stats} />
            <KpiRow s={summary} prev={stats.previous.data} />
            <div className="grid gap-4 xl:grid-cols-2">
              <VolumePanel stats={stats} />
              <RatesPanel
                summary={summary}
                previous={stats.previous.data}
                series={stats.series.data}
                previousSeries={stats.previousSeries.data}
                days={stats.days}
              />
            </div>
            <div className="grid gap-4 xl:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
              <FailureBreakdown failures={summary.failures} sendersLink={`/o/${orgId}/senders${location.search}`} />
              <DomainsPanel stats={stats.domains.data ?? []} selected={f.domainIds} />
            </div>
            <TopSenders senders={stats.senders.data} />
          </div>
        )
      )}
    </>
  )
}

const attentionIcon: Record<AttentionKind, LucideIcon> = {
  senders: ShieldAlert,
  'pass-drop': TrendingDown,
  'no-reports': MailX,
  'spf-note': Info,
}

function NeedsAttention({ stats }: { stats: PeriodStats }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const f = useFilters()
  const location = useLocation()
  const domains = useDomains()
  const summary = stats.summary.data
  const senders = stats.senders.data
  const domainStats = stats.domains.data
  const previousDomainStats = stats.previousDomains.data
  if (!summary || !senders || !domainStats || !previousDomainStats || !domains.data) return null
  const items = attentionItems({
    summary,
    senders,
    domainStats,
    previousDomainStats,
    domains: domains.data.filter((d) => !f.domainIds.length || f.domainIds.includes(d.id)),
    days: stats.days,
  })

  const issues = items.filter((i) => i.tone !== 'info').length
  const notes = items.length - issues
  const action = (i: AttentionItem) => {
    switch (i.kind) {
      case 'senders':
        return { label: t('dashboard.reviewSenders'), to: `/o/${orgId}/senders${location.search}` }
      case 'pass-drop':
        return { label: t('dashboard.openDomain'), to: `/o/${orgId}/domains/${i.domainId}${location.search}` }
      case 'no-reports':
        return i.domainId
          ? { label: t('dashboard.openDomain'), to: `/o/${orgId}/domains/${i.domainId}` }
          : { label: t('dashboard.viewDomains'), to: `/o/${orgId}/domains` }
      case 'spf-note':
        return null
    }
  }

  return (
    <Card>
      <CardHeader
        title={t('dashboard.attention')}
        description={
          items.length === 0
            ? t('dashboard.attentionNone')
            : issues && notes
              ? t('dashboard.issuesAndNotes', { issues, notes })
              : issues
                ? t('dashboard.issues', { count: issues })
                : t('dashboard.notes', { count: notes })
        }
        actions={<TextLink to={`/o/${orgId}/alerts`}>{t('dashboard.allAlerts')}</TextLink>}
      />
      {items.length === 0 ? (
        <div className="flex items-center gap-3 border-t border-line px-5 py-4 text-sm text-ink-2">
          <span className="grid size-8 shrink-0 place-items-center rounded-md bg-good-soft text-good-ink">
            <CircleCheck className="size-4" aria-hidden />
          </span>
          {t('dashboard.allClear', { days: staleDays })}
        </div>
      ) : (
        <ul>
          {items.map((i) => {
            const Icon = attentionIcon[i.kind]
            const a = action(i)
            return (
              <li key={i.key} className="flex flex-col gap-3 border-t border-line px-5 py-3.5 sm:flex-row sm:items-center">
                <div className="flex min-w-0 flex-1 items-start gap-3">
                  <span
                    className={clsx(
                      'grid size-8 shrink-0 place-items-center rounded-md',
                      i.tone === 'critical' && 'bg-critical-soft text-critical-ink',
                      i.tone === 'warning' && 'bg-warning-soft text-warning-ink',
                      i.tone === 'info' && 'bg-surface-2 text-ink-2',
                    )}
                  >
                    <Icon className="size-4" aria-hidden />
                  </span>
                  <div className="min-w-0">
                    <p className="text-sm font-medium">{i.title}</p>
                    <p className="mt-0.5 text-[13px] text-ink-3">{i.description}</p>
                  </div>
                </div>
                {a && (
                  <ButtonBase asChild variant="secondary" size="sm" className="self-start sm:self-center">
                    <Link to={a.to}>{a.label}</Link>
                  </ButtonBase>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

function KpiRow({ s, prev }: { s: StatsSummary; prev?: StatsSummary }) {
  const { t } = useTranslation()
  const delta = (v: number | undefined, unit: '%' | 'pt' = '%', goodWhenUp = true) =>
    v === undefined ? undefined : <Delta value={v} unit={unit} goodWhenUp={goodWhenUp} />
  const blocked = s.quarantined + s.rejected
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
      <Kpi
        label={t('reports.messages')}
        value={fmtNumber(s.messages)}
        delta={delta(change(s.messages, prev?.messages))}
        caption={`${t('dashboard.reports', { count: s.reports })} · ${t('dashboard.receivers', { count: s.reporters })}`}
      />
      <Kpi
        label={t('reports.dmarcPass')}
        value={fmtPercent(s.compliant, s.messages)}
        tone={meterTone(ratio(s.compliant, s.messages))}
        delta={delta(pointChange(s.compliant, s.messages, prev?.compliant, prev?.messages), 'pt')}
        caption={t('report.messagesFailed', { count: s.messages - s.compliant })}
      />
      <Kpi
        label={t('dashboard.dkimAligned')}
        value={fmtPercent(s.dkim_aligned, s.messages)}
        delta={delta(pointChange(s.dkim_aligned, s.messages, prev?.dkim_aligned, prev?.messages), 'pt')}
        caption={t('dashboard.messages', { count: s.dkim_aligned })}
      />
      <Kpi
        label={t('dashboard.spfAligned')}
        value={fmtPercent(s.spf_aligned, s.messages)}
        delta={delta(pointChange(s.spf_aligned, s.messages, prev?.spf_aligned, prev?.messages), 'pt')}
        caption={t('dashboard.messages', { count: s.spf_aligned })}
      />
      <Kpi
        label={t('dashboard.blocked')}
        value={fmtNumber(blocked)}
        delta={delta(change(blocked, prev && prev.quarantined + prev.rejected), '%', false)}
        caption={`${t('report.rejected', { count: s.rejected })} · ${t('report.quarantined', { count: s.quarantined })}`}
      />
    </div>
  )
}

function VolumePanel({ stats }: { stats: PeriodStats }) {
  const { t } = useTranslation()
  const s = stats.summary.data!
  const prev = stats.previous.data
  const failed = s.messages - s.compliant
  const prevFailed = prev ? prev.messages - prev.compliant : undefined
  const failChange = change(failed, prevFailed)
  const summary =
    failChange === undefined
      ? t('dashboard.failedOf', { failed, count: s.messages })
      : Math.abs(failChange) < 0.5
        ? t('dashboard.failuresSteady', { days: stats.days })
        : failChange < 0
          ? t('dashboard.failuresFell', { change: fmtRate(Math.abs(failChange), 0), days: stats.days })
          : t('dashboard.failuresRose', { change: fmtRate(Math.abs(failChange), 0), days: stats.days })
  return (
    <Card>
      <CardHeader title={t('dashboard.volume')} description={summary} />
      <div className="px-5 pb-4">
        <div className="flex gap-6">
          <Figure label={t('dashboard.passed')} dot="bg-bar" value={fmtNumber(s.compliant)} />
          <Figure
            label={t('reports.failed')}
            dot="bg-critical"
            value={fmtNumber(failed)}
            extra={failChange !== undefined && <Delta value={failChange} goodWhenUp={false} />}
          />
        </div>
        <div className="mt-3">{stats.series.data ? <VolumeChart data={stats.series.data} legend={false} /> : <Spinner />}</div>
      </div>
    </Card>
  )
}

type DomainRow = { domain: Domain; stat?: DomainStat }

function domainState(r: DomainRow): { tone: 'good' | 'warning' | 'critical'; label: MessageKey; rank: number } {
  if (!r.stat?.messages) return { tone: 'warning', label: msg('dashboard.state.noReports'), rank: 1 }
  const tone = meterTone(ratio(r.stat.compliant, r.stat.messages))
  return tone === 'good'
    ? { tone, label: msg('dashboard.state.passing'), rank: 3 }
    : tone === 'warning'
      ? { tone, label: msg('dashboard.state.needsWork'), rank: 2 }
      : { tone, label: msg('dashboard.state.failing'), rank: 0 }
}

const maxDomains = 6

function DomainsPanel({ stats, selected }: { stats: DomainStat[]; selected: string[] }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const location = useLocation()
  const domains = useDomains()
  const rows = useMemo(() => {
    const byId = new Map(stats.map((s) => [s.domain_id, s]))
    return (domains.data ?? [])
      .filter((d) => !selected.length || selected.includes(d.id))
      .map((d) => ({ domain: d, stat: byId.get(d.id) }))
      .sort((a, b) => domainState(a).rank - domainState(b).rank || (b.stat?.messages ?? 0) - (a.stat?.messages ?? 0))
  }, [domains.data, stats, selected])
  const attention = rows.filter((r) => domainState(r).tone !== 'good').length
  return (
    <Card>
      <CardHeader
        title={t('nav.domains')}
        description={
          rows.length === 0
            ? t('dashboard.noDomains')
            : attention
              ? t('dashboard.domainsAttention', { attention, count: rows.length })
              : t('dashboard.domainsPass', { count: rows.length })
        }
        actions={<TextLink to={`/o/${orgId}/domains`}>{t('dashboard.allDomains')}</TextLink>}
      />
      <ul>
        {rows.slice(0, maxDomains).map((r) => {
          const st = domainState(r)
          const m = r.stat?.messages ?? 0
          return (
            <li key={r.domain.id} className="border-t border-line">
              <Link
                to={`/o/${orgId}/domains/${r.domain.id}${location.search}`}
                className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 px-5 py-2.5 hover:bg-surface-2/60 sm:grid-cols-[minmax(0,1fr)_8.5rem_auto]"
              >
                <span className="min-w-0">
                  <span className="block truncate text-sm font-medium">{r.domain.name}</span>
                  <span className="block truncate text-xs text-ink-3">
                    {m
                      ? t('dashboard.messages', { count: m })
                      : r.domain.last_report_at
                        ? t('dashboard.lastReport', { when: fmtRelative(r.domain.last_report_at) })
                        : t('dashboard.noReportsYet')}
                    {m > 0 && <span className="sm:hidden"> · {fmtPercent(r.stat!.compliant, m)}</span>}
                  </span>
                </span>
                <span className="hidden sm:block">
                  {m ? <RateBar value={ratio(r.stat!.compliant, m)} label={fmtPercent(r.stat!.compliant, m)} /> : <span className="text-ink-3">–</span>}
                </span>
                <Badge tone={st.tone}>{t(st.label)}</Badge>
              </Link>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

/** EmptyDashboard guides a new organization through the steps that bring reports in. */
function EmptyDashboard() {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const importDialog = useDialogParam('import')
  const domains = useDomains()
  const sources = useQuery({ queryKey: ['sources', orgId], queryFn: () => api.get<Source[]>(`${base}/sources`) })
  if (domains.isPending || sources.isPending) return <Spinner />
  const hasDomain = !!domains.data?.length
  const hasSource = !!sources.data?.length
  const linked = !!domains.data?.some((d) => d.sources.length > 0)
  const steps = [
    {
      done: hasDomain,
      title: t('dashboard.start.domain'),
      text: t('dashboard.start.domainHelp'),
      action: { label: t('dashboard.start.domainAction'), to: `/o/${orgId}/domains?add=1` },
    },
    {
      done: hasSource,
      title: t('dashboard.start.mailbox'),
      text: t('dashboard.start.mailboxHelp'),
      action: { label: t('dashboard.start.mailboxAction'), to: `/o/${orgId}/sources` },
    },
    {
      done: linked,
      title: t('dashboard.start.rua'),
      text: t('dashboard.start.ruaHelp', { example: 'rua=mailto:dmarc@example.com' }),
      action: hasDomain ? { label: t('dashboard.start.ruaAction'), to: `/o/${orgId}/domains` } : undefined,
    },
  ]
  const done = steps.filter((s) => s.done).length

  if (done === steps.length) {
    return (
      <Card>
        <EmptyState icon={<BarChart3 className="size-8" />} title={t('dashboard.noData')}>
          {t('dashboard.noDataHelp')}
          {canAdmin && (
            <div className="mt-4 flex justify-center">
              <Button onClick={() => importDialog.open()}>{t('dashboard.importReports')}</Button>
            </div>
          )}
        </EmptyState>
      </Card>
    )
  }
  return (
    <Card>
      <CardHeader
        title={t('dashboard.start.title')}
        description={t('dashboard.start.progress', { done, count: steps.length })}
        actions={
          canAdmin && (
            <Button size="sm" variant="ghost" onClick={() => importDialog.open()}>
              {t('dashboard.importFiles')}
            </Button>
          )
        }
      />
      <ol>
        {steps.map((s, i) => (
          <li key={s.title} className="flex flex-col gap-3 border-t border-line px-5 py-4 sm:flex-row sm:items-center">
            <div className="flex min-w-0 flex-1 items-start gap-3">
              <span
                className={clsx(
                  'num grid size-7 shrink-0 place-items-center rounded-full text-xs font-medium',
                  s.done ? 'bg-good-soft text-good-ink' : 'border border-line-strong text-ink-2',
                )}
              >
                {s.done ? <Check className="size-4" aria-label={t('dashboard.start.done')} /> : i + 1}
              </span>
              <div className="min-w-0">
                <p className={clsx('text-sm font-medium', s.done && 'text-ink-3 line-through')}>{s.title}</p>
                <p className="mt-0.5 text-[13px] text-ink-3">{s.text}</p>
              </div>
            </div>
            {!s.done && canAdmin && s.action && (
              <ButtonBase asChild variant={i === done ? 'primary' : 'secondary'} size="sm" className="self-start sm:self-center">
                <Link to={s.action.to}>{s.action.label}</Link>
              </ButtonBase>
            )}
          </li>
        ))}
      </ol>
    </Card>
  )
}
