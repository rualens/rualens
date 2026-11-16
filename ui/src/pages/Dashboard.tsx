import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ArrowRight, BarChart3, Check, CircleCheck, Info, MailX, ShieldAlert, TrendingDown, type LucideIcon } from 'lucide-react'
import { useCallback, useMemo, useState, type ReactNode } from 'react'
import { Link, useLocation } from 'react-router'

import { DataTable } from '../components/DataTable'
import { FailureBreakdown } from '../components/FailureBreakdown'
import { Filters } from '../components/Filters'
import { SenderAvatar, SenderStatus } from '../components/SenderStatus'
import { RatesChart, VolumeChart } from '../components/StatsCharts'
import { Badge, Button, Card, CardHeader, Delta, EmptyState, ErrorBox, Kpi, PageHeader, RateBar, Segmented, Spinner } from '../components/ui'
import { ButtonBase } from '../components/ui/button'
import { api, qs } from '../lib/api'
import { attentionItems, staleDays, type AttentionItem, type AttentionKind } from '../lib/attention'
import { periodDays, previousRange } from '../lib/filters'
import { fmtNumber, fmtPercent, fmtRelative, meterTone, ratio } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { dailyRates, type RateMetric } from '../lib/rates'
import { senderConcerning, senderKindLabel } from '../lib/senders'
import { columnHelper } from '../lib/table'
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
  const f = useFilters()
  const stats = usePeriodStats()
  const location = useLocation()
  const { orgId } = useOrg()
  const summary = stats.summary.data

  return (
    <>
      <PageHeader title="Dashboard" description="DMARC compliance across all reporting receivers." actions={<Filters />} />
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
              <RatesPanel stats={stats} />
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

function TextLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link
      to={to}
      className="inline-flex items-center gap-1 text-xs font-medium whitespace-nowrap text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
    >
      {children} <ArrowRight className="size-3.5" aria-hidden />
    </Link>
  )
}

const attentionIcon: Record<AttentionKind, LucideIcon> = {
  senders: ShieldAlert,
  'pass-drop': TrendingDown,
  'no-reports': MailX,
  'spf-note': Info,
}

function NeedsAttention({ stats }: { stats: PeriodStats }) {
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
        return { label: 'Review senders', to: `/o/${orgId}/senders${location.search}` }
      case 'pass-drop':
        return { label: 'Open domain', to: `/o/${orgId}/domains/${i.domainId}${location.search}` }
      case 'no-reports':
        return i.domainId
          ? { label: 'Open domain', to: `/o/${orgId}/domains/${i.domainId}` }
          : { label: 'View domains', to: `/o/${orgId}/domains` }
      case 'spf-note':
        return null
    }
  }

  return (
    <Card>
      <CardHeader
        title="Needs attention"
        description={
          items.length === 0
            ? 'Nothing needs attention in this period.'
            : [
                issues && `${issues} ${issues === 1 ? 'issue' : 'issues'} to review`,
                notes && `${notes === 1 ? 'one note' : `${notes} notes`} about the figures`,
              ]
                .filter(Boolean)
                .join(', and ')
                .replace(/^./, (c) => c.toUpperCase()) + '.'
        }
        actions={<TextLink to={`/o/${orgId}/alerts`}>All alerts</TextLink>}
      />
      {items.length === 0 ? (
        <div className="flex items-center gap-3 border-t border-line px-5 py-4 text-sm text-ink-2">
          <span className="grid size-8 shrink-0 place-items-center rounded-md bg-good-soft text-good-ink">
            <CircleCheck className="size-4" aria-hidden />
          </span>
          Unapproved senders pass, pass rates are steady and every domain received reports in the last {staleDays} days.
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

/** Change in percent between two counts, undefined without a base. */
const change = (cur: number, prev: number | undefined) => (prev ? ((cur - prev) / prev) * 100 : undefined)
/** Change in points between two rates, undefined when either period is empty. */
const pointChange = (part: number, total: number, prevPart?: number, prevTotal?: number) =>
  total && prevTotal ? (ratio(part, total) - ratio(prevPart ?? 0, prevTotal)) * 100 : undefined

function KpiRow({ s, prev }: { s: StatsSummary; prev?: StatsSummary }) {
  const delta = (v: number | undefined, unit: '%' | 'pt' = '%', goodWhenUp = true) =>
    v === undefined ? undefined : <Delta value={v} unit={unit} goodWhenUp={goodWhenUp} />
  const blocked = s.quarantined + s.rejected
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
      <Kpi
        label="Messages"
        value={fmtNumber(s.messages)}
        delta={delta(change(s.messages, prev?.messages))}
        caption={`${fmtNumber(s.reports)} reports · ${fmtNumber(s.reporters)} receivers`}
      />
      <Kpi
        label="DMARC pass"
        value={fmtPercent(s.compliant, s.messages)}
        tone={meterTone(ratio(s.compliant, s.messages))}
        delta={delta(pointChange(s.compliant, s.messages, prev?.compliant, prev?.messages), 'pt')}
        caption={`${fmtNumber(s.messages - s.compliant)} messages failed`}
      />
      <Kpi
        label="DKIM aligned"
        value={fmtPercent(s.dkim_aligned, s.messages)}
        delta={delta(pointChange(s.dkim_aligned, s.messages, prev?.dkim_aligned, prev?.messages), 'pt')}
        caption={`${fmtNumber(s.dkim_aligned)} messages`}
      />
      <Kpi
        label="SPF aligned"
        value={fmtPercent(s.spf_aligned, s.messages)}
        delta={delta(pointChange(s.spf_aligned, s.messages, prev?.spf_aligned, prev?.messages), 'pt')}
        caption={`${fmtNumber(s.spf_aligned)} messages`}
      />
      <Kpi
        label="Blocked"
        value={fmtNumber(blocked)}
        delta={delta(change(blocked, prev && prev.quarantined + prev.rejected), '%', false)}
        caption={`${fmtNumber(s.rejected)} rejected · ${fmtNumber(s.quarantined)} quarantined`}
      />
    </div>
  )
}

function Figure({ label, dot, value, extra }: { label: string; dot?: string; value: ReactNode; extra?: ReactNode }) {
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

function VolumePanel({ stats }: { stats: PeriodStats }) {
  const s = stats.summary.data!
  const prev = stats.previous.data
  const failed = s.messages - s.compliant
  const prevFailed = prev ? prev.messages - prev.compliant : undefined
  const failChange = change(failed, prevFailed)
  const summary =
    failChange === undefined
      ? `${fmtNumber(failed)} of ${fmtNumber(s.messages)} messages failed DMARC.`
      : Math.abs(failChange) < 0.5
        ? `Failures held steady compared with the previous ${stats.days} days.`
        : `Failures ${failChange < 0 ? 'fell' : 'rose'} ${Math.abs(failChange).toFixed(0)}% compared with the previous ${stats.days} days.`
  return (
    <Card>
      <CardHeader title="Message volume" description={summary} />
      <div className="px-5 pb-4">
        <div className="flex gap-6">
          <Figure label="Passed" dot="bg-bar" value={fmtNumber(s.compliant)} />
          <Figure
            label="Failed"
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

const metricCounts: Record<RateMetric, (s: StatsSummary) => number> = {
  dmarc: (s) => s.compliant,
  dkim: (s) => s.dkim_aligned,
  spf: (s) => s.spf_aligned,
}
const metricLabel: Record<RateMetric, string> = { dmarc: 'DMARC pass rate', dkim: 'DKIM alignment', spf: 'SPF alignment' }

function RatesPanel({ stats }: { stats: PeriodStats }) {
  const [metric, setMetric] = useState<RateMetric>('dmarc')
  const s = stats.summary.data!
  const prev = stats.previous.data
  const count = metricCounts[metric]
  const points = pointChange(count(s), s.messages, prev && count(prev), prev?.messages)
  const previous = useMemo(
    () => (stats.previousSeries.data ? dailyRates(stats.previousSeries.data, metric) : undefined),
    [stats.previousSeries.data, metric],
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
        description={summary}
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
            <Figure label={`Previous ${stats.days} days`} dot="bg-ink-3" value={<span className="text-ink-3">{fmtPercent(count(prev), prev.messages)}</span>} />
          )}
        </div>
        <div className="mt-3">
          {stats.series.data ? <RatesChart data={stats.series.data} metric={metric} previous={previous} /> : <Spinner />}
        </div>
      </div>
    </Card>
  )
}

type DomainRow = { domain: Domain; stat?: DomainStat }

function domainState(r: DomainRow): { tone: 'good' | 'warning' | 'critical'; label: string; rank: number } {
  if (!r.stat?.messages) return { tone: 'warning', label: 'No reports', rank: 1 }
  const tone = meterTone(ratio(r.stat.compliant, r.stat.messages))
  return tone === 'good'
    ? { tone, label: 'Passing', rank: 3 }
    : tone === 'warning'
      ? { tone, label: 'Needs work', rank: 2 }
      : { tone, label: 'Failing', rank: 0 }
}

const maxDomains = 6

function DomainsPanel({ stats, selected }: { stats: DomainStat[]; selected: string[] }) {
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
        title="Domains"
        description={
          rows.length === 0
            ? 'No domains yet.'
            : attention
              ? `${attention} of ${rows.length} ${rows.length === 1 ? 'domain needs' : 'domains need'} attention.`
              : `${rows.length === 1 ? 'The domain passes' : `All ${rows.length} domains pass`} DMARC.`
        }
        actions={<TextLink to={`/o/${orgId}/domains`}>All domains</TextLink>}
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
                      ? `${fmtNumber(m)} messages`
                      : r.domain.last_report_at
                        ? `Last report ${fmtRelative(r.domain.last_report_at)}`
                        : 'No reports yet'}
                    {m > 0 && <span className="sm:hidden"> · {fmtPercent(r.stat!.compliant, m)}</span>}
                  </span>
                </span>
                <span className="hidden sm:block">
                  {m ? <RateBar value={ratio(r.stat!.compliant, m)} label={fmtPercent(r.stat!.compliant, m)} /> : <span className="text-ink-3">–</span>}
                </span>
                <Badge tone={st.tone}>{st.label}</Badge>
              </Link>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

const col = columnHelper<Sender>()
const maxSenders = 6

/** senderHref opens the Senders page searching for a sender, with the current filters. */
function senderHref(orgId: string, search: string, s: Sender) {
  const p = new URLSearchParams(search)
  p.set('q', s.key)
  return `/o/${orgId}/senders?${p}`
}

function TopSenders({ senders }: { senders?: Sender[] }) {
  const { orgId } = useOrg()
  const { search } = useLocation()
  const href = useCallback((s: Sender) => senderHref(orgId, search, s), [orgId, search])
  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: 'Sender',
          meta: { primary: true },
          cell: ({ row: { original: s } }) => (
            <Link to={href(s)} className="flex max-w-full items-center gap-2.5">
              <SenderAvatar name={s.name} />
              <span className="min-w-0">
                <span className="block max-w-64 truncate font-medium" title={s.name}>
                  {s.name}
                </span>
                <span className="block text-xs text-ink-3">
                  {senderKindLabel[s.kind]}
                  {s.kind !== 'ip' && ` · ${fmtNumber(s.ip_count)} ${s.ip_count === 1 ? 'IP' : 'IPs'}`}
                </span>
              </span>
            </Link>
          ),
        }),
        col.display({ id: 'status', header: 'Status', cell: ({ row: { original: s } }) => <SenderStatus s={s} /> }),
        col.accessor('messages', { header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.display({
          id: 'pass',
          header: 'DMARC pass',
          cell: ({ row: { original: s } }) => <RateBar value={ratio(s.compliant, s.messages)} label={fmtPercent(s.compliant, s.messages)} />,
        }),
        col.display({
          id: 'dkim',
          header: 'DKIM',
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.dkim_aligned, s.messages, 0)}</span>,
        }),
        col.display({
          id: 'spf',
          header: 'SPF',
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.spf_aligned, s.messages, 0)}</span>,
        }),
      ]),
    [href],
  )
  const list = senders ?? []
  return (
    <Card>
      <CardHeader
        title="Top senders"
        description="Services sending as your domains, grouped by provider or network."
        actions={
          list.length > 0 && (
            <TextLink to={`/o/${orgId}/senders${search}`}>
              All {fmtNumber(list.length)} {list.length === 1 ? 'sender' : 'senders'}
            </TextLink>
          )
        }
      />
      {!senders ? (
        <Spinner />
      ) : (
        <DataTable
          label="Top senders"
          columns={columns}
          data={list.slice(0, maxSenders)}
          rowKey={(s) => s.key}
          rowHref={href}
          sortable={false}
          rowClassName={(s) => (!s.is_approved && senderConcerning(s) > 0 ? 'failing' : undefined)}
        />
      )}
    </Card>
  )
}

/** EmptyDashboard guides a new organization through the steps that bring reports in. */
function EmptyDashboard() {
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
      title: 'Add a domain',
      text: 'The domains you send mail as.',
      action: { label: 'Add domain', to: `/o/${orgId}/domains?add=1` },
    },
    {
      done: hasSource,
      title: 'Connect a mailbox',
      text: 'The mailbox your DMARC reports arrive in, read every day.',
      action: { label: 'Add source', to: `/o/${orgId}/sources` },
    },
    {
      done: linked,
      title: 'Publish rua',
      text: 'Point the rua tag of each DMARC record at that mailbox, e.g. rua=mailto:dmarc@example.com. Reports start the next day.',
      action: hasDomain ? { label: 'Open domains', to: `/o/${orgId}/domains` } : undefined,
    },
  ]
  const done = steps.filter((s) => s.done).length

  if (done === steps.length) {
    return (
      <Card>
        <EmptyState icon={<BarChart3 className="size-8" />} title="No report data in this period">
          Reports appear here once a source collects them, or after you import report files. Try a longer period.
          {canAdmin && (
            <div className="mt-4 flex justify-center">
              <Button onClick={() => importDialog.open()}>Import reports</Button>
            </div>
          )}
        </EmptyState>
      </Card>
    )
  }
  return (
    <Card>
      <CardHeader
        title="Get started"
        description={`${done} of ${steps.length} done. RuaLens reads the aggregate reports receivers send to your rua address.`}
        actions={
          canAdmin && (
            <Button size="sm" variant="ghost" onClick={() => importDialog.open()}>
              Import report files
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
                {s.done ? <Check className="size-4" aria-label="Done" /> : i + 1}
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
