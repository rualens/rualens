import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import {
  ArrowLeft,
  BarChart3,
  CircleCheck,
  FileText,
  Globe,
  History,
  Inbox,
  LayoutDashboard,
  Minus,
  Network,
  Plus,
  RefreshCw,
  ScrollText,
  Send,
  Server,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'

import { BIMICard, DKIMCard, MTASTSCard, RecordValue } from '../components/DNSCards'
import { DataTable } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { DNSFixProvider } from '../components/DNSFix'
import { Findings } from '../components/Findings'
import { PolicyTag } from '../components/PolicyTag'
import { RatesPanel, TextLink } from '../components/RatesPanel'
import { OnboardingCard } from '../components/OnboardingCard'
import { RolloutCard } from '../components/RolloutCard'
import { SPFCard } from '../components/SPFTree'
import { type ChartMarker } from '../components/StatsCharts'
import { TLSCard } from '../components/TLSCard'
import { TopSenders } from '../components/TopSenders'
import {
  Badge,
  Button,
  Card,
  CardHeader,
  Delta,
  EmptyState,
  ErrorBox,
  Field,
  Kpi,
  Modal,
  PageHeader,
  RateBar,
  Select,
  Spinner,
  type Tone,
} from '../components/ui'
import { ButtonBase } from '../components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs'
import { api, qs } from '../lib/api'
import { dmarcTagInfo, healthCells, parentDomain, type HealthCell } from '../lib/domains'
import { periodDays, previousRange } from '../lib/filters'
import { fmtDate, fmtDateTime, fmtNumber, fmtPercent, fmtRelative, meterTone, policyTone, ratio } from '../lib/format'
import { msg } from '../lib/i18n'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import { change, pointChange } from '../lib/rates'
import { senderSegment } from '../lib/senders'
import { columnHelper } from '../lib/table'
import type {
  DNSChange,
  DNSCheck,
  DNSFinding,
  DNSRecordCheck,
  Domain,
  Page,
  ReportSummary,
  RolloutStatus,
  Sender,
  Source,
  SPFAnalysis,
  StatsSummary,
  TimeseriesPoint,
} from '../lib/types'

export default function DomainDetailPage() {
  const { t } = useTranslation()
  const { domainId = '' } = useParams()
  const { orgId } = useOrg()
  const domains = useDomains()

  if (domains.isPending) return <Spinner />
  if (domains.error) return <ErrorBox error={domains.error} />
  const d = domains.data.find((x) => x.id === domainId)

  return d ? (
    <DNSFixProvider domainId={d.id}>
      <DomainView domain={d} />
    </DNSFixProvider>
  ) : (
    <Card>
      <EmptyState
        icon={<Globe />}
        title={t('domain.notFound')}
        action={
          <Link to={`/o/${orgId}/domains`}>
            <Button>
              <ArrowLeft /> {t('nav.domains')}
            </Button>
          </Link>
        }
      >
        {t('domain.notFoundHelp')}
      </EmptyState>
    </Card>
  )
}

const tabs = [
  ['overview', msg('domain.tabs.overview'), LayoutDashboard],
  ['dns', msg('domain.tabs.dns'), Server],
  ['senders', msg('nav.senders'), Send],
  ['reports', msg('domain.tabs.reports'), ScrollText],
  ['history', msg('domain.tabs.history'), History],
] as const
type Tab = (typeof tabs)[number][0]

/** useDomainQueries loads what the domain page shows, shared by its tabs. */
function useDomainQueries(d: Domain) {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const dns = useQuery({
    queryKey: ['dns', orgId, d.id],
    queryFn: () => api.get<DNSCheck>(`${base}/domains/${d.id}/dns`),
    staleTime: 5 * 60_000,
  })
  const spf = useQuery({
    queryKey: ['spf', orgId, d.id],
    queryFn: () => api.get<SPFAnalysis>(`${base}/domains/${d.id}/spf`),
    staleTime: 5 * 60_000,
  })
  const rollout = useQuery({
    queryKey: ['rollout', orgId, d.id],
    queryFn: () => api.get<RolloutStatus>(`${base}/domains/${d.id}/rollout`),
  })
  const history = useInfiniteQuery({
    queryKey: ['dns-history', orgId, d.id],
    queryFn: ({ pageParam }) =>
      api.get<DNSChange[]>(`${base}/domains/${d.id}/dns/history${qs({ limit: historyPage, before: pageParam })}`),
    initialPageParam: '',
    getNextPageParam: (last) => (last.length === historyPage ? String(last[last.length - 1].id) : undefined),
  })
  const [prevFrom, prevTo] = previousRange(f.from, f.to)
  const q = qs({ from: f.from, to: f.to, domain_id: d.id })
  const pq = qs({ from: prevFrom, to: prevTo, domain_id: d.id })
  const get = <T,>(key: string, path: string, query: string) => ({
    queryKey: [key, orgId, query],
    queryFn: () => api.get<T>(`${base}${path}${query}`),
  })
  return {
    q,
    days: periodDays(f.from, f.to),
    dns,
    spf,
    rollout,
    history,
    summary: useQuery(get<StatsSummary>('stats-summary', '/stats/summary', q)),
    previous: useQuery(get<StatsSummary>('stats-summary', '/stats/summary', pq)),
    series: useQuery(get<TimeseriesPoint[]>('stats-timeseries', '/stats/timeseries', q)),
    previousSeries: useQuery(get<TimeseriesPoint[]>('stats-timeseries', '/stats/timeseries', pq)),
    senders: useQuery(get<Sender[]>('senders', '/senders', q)),
    previousSenders: useQuery(get<Sender[]>('senders', '/senders', pq)),
  }
}

type DomainQueries = ReturnType<typeof useDomainQueries>

function DomainView({ domain: d }: { domain: Domain }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const tab: Tab = tabs.some(([v]) => v === params.get('tab')) ? (params.get('tab') as Tab) : 'overview'
  const setTab = (v: string) =>
    setParams(
      (p) => {
        if (v === 'overview') p.delete('tab')
        else p.set('tab', v)
        return p
      },
      { replace: true },
    )
  const data = useDomainQueries(d)
  const { dns, spf } = data
  const parent = parentDomain(d, useDomains().data ?? [])
  const checking = dns.isFetching || spf.isFetching

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: t('nav.domains'), to: `/o/${orgId}/domains` }, { label: d.name }]}
        title={
          <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
            <span className="min-w-0 break-all">{d.name}</span>
            <span className="text-base font-normal">
              <PolicyTag policy={dns.data ? (dns.data.dmarc.tags?.p ?? '') : d.policy} parent={parent} />
            </span>
          </span>
        }
        description={[
          t('domain.added', { date: fmtDate(d.created_at) }),
          d.last_report_at ? t('domain.lastReport', { when: fmtRelative(d.last_report_at) }) : t('domain.neverReported'),
          d.dns_checked_at && t('domain.dnsChecked', { when: fmtRelative(d.dns_checked_at) }),
        ]
          .filter(Boolean)
          .join(' · ')}
        secondary={[
          { label: t('domain.openDashboard'), icon: <BarChart3 className="size-4" />, onSelect: () => void navigate(`/o/${orgId}?domain=${d.id}`) },
        ]}
        actions={
          <>
            <Filters domains={false} />
            <Button
              loading={checking}
              onClick={() => {
                void dns.refetch()
                void spf.refetch()
              }}
            >
              {!checking && <RefreshCw className="size-4" />} {t('domain.checkDns')}
            </Button>
          </>
        }
      />
      <div className="space-y-4">
        <HealthStrip domain={d} parent={parent} dns={dns.data} spf={spf.data} error={dns.error} onOpen={() => setTab('dns')} />
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList aria-label={t('domain.sections')}>
            {tabs.map(([value, label, Icon]) => (
              <TabsTrigger key={value} value={value}>
                <Icon className="size-4" aria-hidden />
                {t(label)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="overview" className="mt-4">
            <OverviewTab domain={d} data={data} />
          </TabsContent>
          <TabsContent value="dns" className="mt-4">
            <DNSTab domain={d} data={data} />
          </TabsContent>
          <TabsContent value="senders" className="mt-4">
            <SendersTab domain={d} data={data} />
          </TabsContent>
          <TabsContent value="reports" className="mt-4">
            <ReportsTab domain={d} />
          </TabsContent>
          <TabsContent value="history" className="mt-4">
            <HistoryCard data={data} />
          </TabsContent>
        </Tabs>
      </div>
    </>
  )
}

function HealthStrip({
  domain: d,
  parent,
  dns,
  spf,
  error,
  onOpen,
}: {
  domain: Domain
  parent?: string
  dns?: DNSCheck
  spf?: SPFAnalysis
  error: Error | null
  onOpen: () => void
}) {
  if (error) return <ErrorBox error={error} />
  const cells: (HealthCell | null)[] = dns ? healthCells(dns, spf, d, parent) : Array<null>(5).fill(null)
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
      {cells.map((c, i) =>
        c ? (
          <button
            key={c.key}
            type="button"
            onClick={onOpen}
            className={clsx(
              'min-w-0 rounded-lg bg-surface px-4 py-3 text-left hover:bg-surface-2 focus-visible:outline-2 focus-visible:outline-accent',
              i === 4 && 'col-span-2 md:col-span-1',
            )}
          >
            <span className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
              <span className="text-sm font-medium">{c.title}</span>
              <Badge tone={c.tone}>{c.label}</Badge>
            </span>
            <span className="mt-1.5 block text-xs break-words text-ink-3">{c.text}</span>
          </button>
        ) : (
          <div key={i} className="h-21 animate-pulse rounded-lg bg-surface" aria-hidden />
        ),
      )}
    </div>
  )
}

function OverviewTab({ domain: d, data }: { domain: Domain; data: DomainQueries }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const { search } = useLocation()
  const r = data.rollout.data
  // The rollout leads while it is incomplete or at risk, and closes the page once it is done.
  const rolloutFirst = !!r && (!r.done || r.blockers.length > 0)
  const rollout = <RolloutCard domainId={d.id} liveRecords={data.dns.data?.dmarc.records} />
  const s = data.summary.data
  const prev = data.previous.data
  const review = data.senders.data?.filter((x) => senderSegment(x) === 'review').length
  const prevReview = data.previousSenders.data?.filter((x) => senderSegment(x) === 'review').length
  const markers = useMemo<ChartMarker[]>(
    () =>
      (data.history.data?.pages.flat() ?? [])
        .filter((c) => c.previous !== null)
        .map((c) => ({ day: c.changed_at.slice(0, 10), label: t('domain.recordChanged', { record: recordLabel(c) }) })),
    [data.history.data, t],
  )
  const sendersLink = () => {
    const p = new URLSearchParams(search)
    p.delete('tab')
    p.set('domain', d.id)
    return `/o/${orgId}/senders?${p}`
  }
  const delta = (v: number | undefined, unit: '%' | 'pt' = '%', goodWhenUp = true) =>
    v === undefined ? undefined : <Delta value={v} unit={unit} goodWhenUp={goodWhenUp} />

  return (
    <div className="space-y-4">
      {d.last_report_at === null ? <OnboardingCard domainId={d.id} /> : d.sources.length === 0 && <NoSource domain={d} />}
      {rolloutFirst && rollout}
      {data.summary.error && <ErrorBox error={data.summary.error} />}
      {s && (
        <>
          <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
            <Kpi
              label={t('reports.messages')}
              value={fmtNumber(s.messages)}
              delta={delta(change(s.messages, prev?.messages))}
              caption={`${t('dashboard.reports', { count: s.reports })} · ${t('dashboard.receivers', { count: s.reporters })}`}
            />
            <Kpi
              label={t('reports.dmarcPass')}
              value={s.messages ? fmtPercent(s.compliant, s.messages) : '–'}
              tone={s.messages ? meterTone(ratio(s.compliant, s.messages)) : undefined}
              delta={delta(pointChange(s.compliant, s.messages, prev?.compliant, prev?.messages), 'pt')}
              caption={t('report.messagesFailed', { count: s.messages - s.compliant })}
            />
            <Kpi
              label={t('domain.blocked')}
              value={fmtNumber(s.quarantined + s.rejected)}
              delta={delta(change(s.quarantined + s.rejected, prev && prev.quarantined + prev.rejected), '%', false)}
              caption={`${t('report.rejected', { count: s.rejected })} · ${t('report.quarantined', { count: s.quarantined })}`}
            />
            <Kpi
              label={t('domain.unapprovedFailing')}
              value={review === undefined ? '…' : fmtNumber(review)}
              tone={review ? 'critical' : undefined}
              delta={review !== undefined ? delta(change(review, prevReview), '%', false) : undefined}
              caption={
                <Link to={sendersLink()} className="underline decoration-line-strong underline-offset-2 hover:decoration-current">
                  {t('domain.sendersToReview')}
                </Link>
              }
            />
          </div>
          {s.messages > 0 ? (
            <RatesPanel
              summary={s}
              previous={prev}
              series={data.series.data}
              previousSeries={data.previousSeries.data}
              days={data.days}
              markers={markers}
              description={t('domain.markersHelp')}
            />
          ) : (
            <Card>
              <EmptyState icon={<BarChart3 className="size-8" />} title={t('reports.empty')}>
                {t('domain.noReportsHelp', { domain: d.name })}
              </EmptyState>
            </Card>
          )}
        </>
      )}
      <FindingsCard dns={data.dns.data} spf={data.spf.data} />
      {!rolloutFirst && rollout}
    </div>
  )
}

/** NoSource offers to connect the mailbox that receives the domain's reports. */
function NoSource({ domain: d }: { domain: Domain }) {
  const { t } = useTranslation()
  const { orgId, canAdmin } = useOrg()
  const [linking, setLinking] = useState(false)
  return (
    <Card>
      <div className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-center">
        <div className="flex min-w-0 flex-1 items-start gap-3">
          <span className="grid size-8 shrink-0 place-items-center rounded-md bg-warning-soft text-warning-ink">
            <Inbox className="size-4" aria-hidden />
          </span>
          <div className="min-w-0">
            <p className="text-sm font-medium">{t('domain.noSource', { domain: d.name })}</p>
            <p className="mt-0.5 text-[13px] text-ink-3">{t('domain.noSourceHelp')}</p>
          </div>
        </div>
        {canAdmin && (
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={() => setLinking(true)}>
              {t('domain.linkSource')}
            </Button>
            <ButtonBase asChild size="sm" variant="primary">
              <Link to={`/o/${orgId}/sources?add=1`}>{t('dashboard.start.mailboxAction')}</Link>
            </ButtonBase>
          </div>
        )}
      </div>
      <LinkSourceModal domain={d} open={linking} onClose={() => setLinking(false)} />
    </Card>
  )
}

function LinkSourceModal({ domain: d, open, onClose }: { domain: Domain; open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const sources = useQuery({ queryKey: ['sources', orgId], queryFn: () => api.get<Source[]>(`${base}/sources`), enabled: open })
  const [id, setID] = useState('')
  const chosen = sources.data?.find((s) => s.id === id) ?? sources.data?.[0]
  const link = useMutation({
    mutationFn: (s: Source) =>
      api.patch(`${base}/sources/${s.id}`, { manual_domain_ids: [...new Set([...s.manual_domain_ids, d.id])] }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['sources', orgId] })
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
      onClose()
    },
  })
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={t('domain.linkTitle', { domain: d.name })}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" disabled={!chosen} loading={link.isPending} onClick={() => chosen && link.mutate(chosen)}>
            {t('domain.link')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-ink-2">{t('domain.linkHelp')}</p>
        {sources.isPending ? (
          <Spinner />
        ) : sources.error ? (
          <ErrorBox error={sources.error} />
        ) : sources.data.length === 0 ? (
          <p className="text-sm text-ink-3">{t('domain.noSources')}</p>
        ) : (
          <Field label={t('domain.source')}>
            <Select value={chosen?.id ?? ''} onChange={(e) => setID(e.target.value)} className="w-full">
              {sources.data.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
        {link.error && <ErrorBox error={link.error} />}
      </div>
    </Modal>
  )
}

/** FindingsCard gathers what the DNS checks found, by record. */
function FindingsCard({ dns, spf }: { dns?: DNSCheck; spf?: SPFAnalysis }) {
  const { t } = useTranslation()
  if (!dns) return null
  const groups: [string, DNSFinding[], string][] = [
    ['DMARC', dns.dmarc.findings, `_dmarc.${dns.domain}`],
    ['SPF', [...dns.spf.findings, ...(spf?.findings ?? [])], dns.domain],
    ...dns.dkim.map((k): [string, DNSFinding[], string] => [`DKIM ${k.selector}`, k.findings, `${k.selector}._domainkey.${dns.domain}`]),
    ['MTA-STS', dns.mta_sts?.findings ?? [], `_mta-sts.${dns.domain}`],
    ['BIMI', dns.bimi?.findings ?? [], `default._bimi.${dns.domain}`],
    ['MX', dns.mx?.findings ?? [], dns.domain],
  ]
  const found = groups.filter(([, f]) => f.length > 0)
  const all = found.flatMap(([, f]) => f)
  const count = all.filter((f) => f.severity !== 'info').length
  const notes = all.length - count
  return (
    <Card>
      <CardHeader
        title={t('domain.findings')}
        description={count ? t('domain.findingsIssues', { count }) : notes ? t('domain.findingsNotes', { count: notes }) : t('domain.findingsLive')}
      />
      {found.length === 0 ? (
        <div className="flex items-center gap-3 border-t border-line px-5 py-4 text-sm text-ink-2">
          <span className="grid size-8 shrink-0 place-items-center rounded-md bg-good-soft text-good-ink">
            <CircleCheck className="size-4" aria-hidden />
          </span>
          {t('domain.findingsNone')}
        </div>
      ) : (
        <ul>
          {found.map(([title, findings, name]) => (
            <li key={title} className="space-y-2 border-t border-line px-5 py-3.5">
              <h3 className="text-sm font-medium">{title}</h3>
              <Findings findings={findings} name={name} />
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

function DNSTab({ domain: d, data }: { domain: Domain; data: DomainQueries }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const dns = data.dns
  if (dns.isPending) return <Spinner label={t('domain.lookingUp')} />
  if (dns.error) return <ErrorBox error={dns.error} />
  const c = dns.data
  return (
    <div className="space-y-4">
      {d.dns && (
        <p className="flex items-center gap-2 text-sm text-ink-2">
          <Network className="size-4 shrink-0" aria-hidden />
          <span>
            {t('domain.managedBy', { connection: d.dns.connection_name, zone: d.dns.zone })}{' '}
            <Link to={`/o/${orgId}/dns`} className="underline decoration-line-strong underline-offset-2 hover:decoration-current">
              {t('domain.manageConnection')}
            </Link>
          </span>
        </p>
      )}
      <DMARCRecord check={c.dmarc} name={`_dmarc.${c.domain}`} />
      <SPFCard domainId={d.id} record={<RecordSection name={c.domain} rec={c.spf} />} />
      <DKIMCard domainId={d.id} domain={c.domain} keys={c.dkim} />
      <div className="grid gap-4 lg:grid-cols-2">
        {c.mta_sts && <MTASTSCard domain={c.domain} check={c.mta_sts} />}
        <TLSCard domainId={d.id} domain={c.domain} check={c.mta_sts} />
        {c.bimi && <BIMICard domain={c.domain} check={c.bimi} />}
        {c.mx && <MXCard domain={c.domain} check={c.mx} />}
      </div>
    </div>
  )
}

/** The DMARC tags in the order they are usually written, each shown even when the record leaves it out. */
const dmarcTagOrder = ['v', 'p', 'sp', 'np', 'pct', 'adkim', 'aspf', 'rua', 'ruf', 'fo', 'rf', 'ri']

/** dmarcRows lists the tags of a DMARC record with what applies when one is left out: a default, or another tag. */
function dmarcRows(tags: Record<string, string>): { tag: string; value?: string; implied?: string; from?: string }[] {
  const implied: Record<string, { value?: string; from?: string }> = {
    sp: { value: tags.p, from: 'p' },
    np: tags.sp ? { value: tags.sp, from: 'sp' } : { value: tags.p, from: 'p' },
    pct: { value: '100' },
    adkim: { value: 'r' },
    aspf: { value: 'r' },
    fo: { value: '0' },
    rf: { value: 'afrf' },
    ri: { value: '86400' },
  }
  const extra = Object.keys(tags).filter((k) => !dmarcTagOrder.includes(k))
  return [...dmarcTagOrder, ...extra].map((tag) =>
    tag in tags ? { tag, value: tags[tag] } : { tag, implied: implied[tag]?.value, from: implied[tag]?.from },
  )
}

/** DMARCRecord shows the published record, each tag with what it means, and the findings. */
function DMARCRecord({ check, name }: { check: DNSRecordCheck; name: string }) {
  const { t } = useTranslation()
  const tags = check.tags ?? {}
  return (
    <Card>
      <CardHeader title={'DMARC'} description={t('domain.dmarcHelp')} />
      <div className="space-y-4 px-5 pb-4">
        <RecordSection name={name} rec={check} findings={false} />
        {Object.keys(tags).length > 0 && (
          <div className="overflow-hidden rounded-md border border-line">
            <table className="w-full text-left text-[13px]">
              <thead className="bg-surface-2 text-xs text-ink-3">
                <tr>
                  <th className="px-3 py-2 font-medium">{t('domain.tagsTag')}</th>
                  <th className="px-3 py-2 font-medium">{t('domain.tagsValue')}</th>
                  <th className="px-3 py-2 font-medium max-sm:hidden">{t('domain.tagsMeaning')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {dmarcRows(tags).map((r) => (
                  <tr key={r.tag} className="align-top">
                    <td className="w-20 px-3 py-2 font-mono text-xs">{r.tag}</td>
                    <td className="px-3 py-2 sm:w-64">
                      {r.value !== undefined ? (
                        <span className="font-mono text-xs break-all">{r.value}</span>
                      ) : r.implied !== undefined ? (
                        <span className="text-ink-3">
                          <span className="font-mono text-xs">{r.implied}</span>{' '}
                          <span className="text-xs">({r.from ? t('domain.tagInherited', { tag: r.from }) : t('domain.tagDefault')})</span>
                        </span>
                      ) : (
                        <span className="text-xs text-ink-3">{t('domain.tagNotSet')}</span>
                      )}
                      <p className="mt-0.5 text-ink-3 sm:hidden">{dmarcTagInfo(r.tag) ?? t('dmarcTags.unknown')}</p>
                    </td>
                    <td className="px-3 py-2 text-ink-3 max-sm:hidden">{dmarcTagInfo(r.tag) ?? t('dmarcTags.unknown')}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Findings findings={check.findings} name={name} />
      </div>
    </Card>
  )
}

/** MXCard shows the MX records, and the records of a parked domain when it looks like one. */
function MXCard({ domain, check }: { domain: string; check: DNSRecordCheck }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader title={'MX'} description={t('domain.mxHelp')} />
      <div className="px-5 pb-4">
        <RecordSection name={domain} rec={check} type="MX" />
      </div>
    </Card>
  )
}

function RecordSection({
  name,
  rec,
  findings = true,
  type = 'TXT',
}: {
  name: string
  rec: DNSRecordCheck
  findings?: boolean
  type?: string
}) {
  const { t } = useTranslation()
  return (
    <section className="min-w-0">
      <p className="mb-1 text-xs break-all text-ink-3">
        {type} {name}
      </p>
      {rec.records.length === 0 && <p className="mb-2 text-sm text-ink-3">{t('domain.noRecord')}</p>}
      {rec.records.map((r) => (
        <RecordValue key={r} value={r} />
      ))}
      {findings && <Findings findings={rec.findings} name={name} />}
    </section>
  )
}

function SendersTab({ domain: d, data }: { domain: Domain; data: DomainQueries }) {
  const { t } = useTranslation()
  const { search } = useLocation()
  const p = new URLSearchParams(search)
  p.delete('tab')
  p.set('domain', d.id)
  if (data.senders.error) return <ErrorBox error={data.senders.error} />
  return (
    <TopSenders
      senders={data.senders.data}
      search={`?${p}`}
      max={15}
      description={t('domain.sendersHelp', { domain: d.name })}
    />
  )
}

const reportCol = columnHelper<ReportSummary>()

function ReportsTab({ domain: d }: { domain: Domain }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const f = useFilters()
  const q = qs({ from: f.from, to: f.to, domain_id: d.id, limit: 15 })
  const reports = useQuery({
    queryKey: ['reports', orgId, q],
    queryFn: () => api.get<Page<ReportSummary>>(`${base}/reports${q}`),
  })
  const columns = useMemo(
    () =>
      reportCol.columns([
        reportCol.accessor('date_begin', {
          header: t('tlsPage.period'),
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/reports/${c.row.original.id}`} className="font-medium whitespace-nowrap">
              {fmtDate(c.getValue())}
            </Link>
          ),
        }),
        reportCol.accessor('reporter_org', { header: t('tlsPage.reporter'), cell: (c) => <span className="text-ink-2">{c.getValue()}</span> }),
        reportCol.accessor('policy_p', {
          header: t('report.policy'),
          cell: (c) => (
            <Badge tone={policyTone(c.getValue())} icon={false}>
              {c.getValue() || 'none' /* i18n-ignore: a DMARC policy value */}
            </Badge>
          ),
        }),
        reportCol.accessor('message_count', { header: t('reports.messages'), meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        reportCol.display({
          id: 'pass',
          header: t('reports.dmarcPass'),
          cell: ({ row: { original: r } }) => (
            <RateBar value={ratio(r.compliant_count, r.message_count)} label={fmtPercent(r.compliant_count, r.message_count)} />
          ),
        }),
      ]),
    [orgId, t],
  )
  const total = reports.data?.total ?? 0
  return (
    <Card>
      <CardHeader
        title={t('nav.aggregate')}
        description={reports.data ? t('domain.reportsHelp', { count: total }) : undefined}
        actions={total > 0 && <TextLink to={`/o/${orgId}/reports?domain=${d.id}&from=${f.from}&to=${f.to}`}>{t('domain.allReports')}</TextLink>}
      />
      {reports.isPending ? (
        <Spinner />
      ) : reports.error ? (
        <div className="px-5 pb-4">
          <ErrorBox error={reports.error} />
        </div>
      ) : reports.data.items.length === 0 ? (
        <EmptyState icon={<FileText className="size-8" />} title={t('reports.empty')} />
      ) : (
        <DataTable
          label={t('domain.reportsFor', { domain: d.name })}
          columns={columns}
          data={reports.data.items}
          rowKey={(r) => r.id}
          rowHref={(r) => `/o/${orgId}/reports/${r.id}`}
          sortable={false}
        />
      )}
    </Card>
  )
}

function HistoryCard({ data }: { data: DomainQueries }) {
  const { t } = useTranslation()
  const history = data.history
  const changes = history.data?.pages.flat() ?? []
  return (
    <Card>
      <CardHeader title={t('domain.history')} description={t('domain.historyHelp')} />
      {history.isPending ? (
        <Spinner />
      ) : history.error ? (
        <div className="p-4">
          <ErrorBox error={history.error} />
        </div>
      ) : changes.length === 0 ? (
        <EmptyState icon={<History className="size-8" />} title={t('domain.noChecks')}>
          {t('domain.noChecksHelp')}
        </EmptyState>
      ) : (
        <>
          <ol className="divide-y divide-line border-t border-line">
            {changes.map((c) => (
              <ChangeItem key={c.id} change={c} />
            ))}
          </ol>
          {history.hasNextPage && (
            <div className="border-t border-line p-3 text-center">
              <Button size="sm" loading={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>
                {t('domain.olderChanges')}
              </Button>
            </div>
          )}
        </>
      )}
    </Card>
  )
}

const historyPage = 20

const recordLabel = (c: DNSChange) => (c.name ? `${c.label} ${c.name}` : c.label)

function ChangeItem({ change: c }: { change: DNSChange }) {
  const { t } = useTranslation()
  const prev = c.previous ?? []
  const removed = prev.filter((r) => !c.current.includes(r))
  const added = c.current.filter((r) => !prev.includes(r))
  const [what, tone]: [string, Tone] =
    c.previous === null
      ? [t('domain.change.firstSeen'), 'neutral']
      : c.current.length === 0
        ? [t('domain.change.removed'), 'warning']
        : prev.length === 0
          ? [t('domain.change.published'), 'good']
          : [t('domain.change.changed'), 'info']
  return (
    <li className="px-5 py-3">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <span className="text-sm font-semibold">{recordLabel(c)}</span>
        <Badge tone={tone}>{what}</Badge>
        <span className="ml-auto text-xs text-ink-3">{fmtDateTime(c.changed_at)}</span>
      </div>
      {c.previous === null ? (
        c.current.length === 0 ? (
          <p className="text-sm text-ink-3">{t('domain.noRecord')}</p>
        ) : (
          c.current.map((r) => <DiffLine key={r} text={r} />)
        )
      ) : (
        <>
          {removed.map((r) => (
            <DiffLine key={`-${r}`} text={r} kind="removed" />
          ))}
          {added.map((r) => (
            <DiffLine key={`+${r}`} text={r} kind="added" />
          ))}
        </>
      )}
    </li>
  )
}

function DiffLine({ text, kind }: { text: string; kind?: 'added' | 'removed' }) {
  const { t } = useTranslation()
  const Icon = kind === 'added' ? Plus : kind === 'removed' ? Minus : null
  return (
    <div
      className={clsx(
        'mb-1 flex items-start gap-2 rounded-md bg-surface-2 p-2 font-mono text-xs',
        kind === 'added' && 'text-good-ink',
        kind === 'removed' && 'text-critical-ink',
      )}
    >
      {Icon && <Icon className="mt-px size-3.5 shrink-0" aria-label={t(kind === 'added' ? 'domain.change.added' : 'domain.change.removedLine')} />}
      <span className={clsx('min-w-0 break-all whitespace-pre-wrap', kind === 'removed' && 'line-through decoration-1')}>{text}</span>
    </div>
  )
}
