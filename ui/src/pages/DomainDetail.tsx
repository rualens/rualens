import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, BarChart3, Globe, History, Minus, Plus, RefreshCw } from 'lucide-react'
import { useMemo } from 'react'
import { Link, useParams } from 'react-router'

import { BIMICard, DKIMCard, MTASTSCard } from '../components/DNSCards'
import { Filters } from '../components/Filters'
import { Findings } from '../components/Findings'
import { RolloutCard } from '../components/RolloutCard'
import { TLSCard } from '../components/TLSCard'
import { SPFCard } from '../components/SPFTree'
import { RatesChart, type ChartMarker } from '../components/StatsCharts'
import {
  Badge,
  Button,
  Card,
  CardHeader,
  DescItem,
  EmptyState,
  ErrorBox,
  PageHeader,
  RateBar,
  Spinner,
  type Tone,
} from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtDate, fmtDateTime, fmtNumber, fmtPercent, fmtRelative, policyTone, ratio } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import type { DNSChange, DNSCheck, DNSRecordCheck, Domain, TimeseriesPoint } from '../lib/types'


export default function DomainDetailPage() {
  const { domainId = '' } = useParams()
  const { orgId } = useOrg()
  const domains = useDomains()

  if (domains.isPending) return <Spinner />
  if (domains.error) return <ErrorBox error={domains.error} />
  const d = domains.data.find((x) => x.id === domainId)

  return (
    <>
      {d ? (
        <DomainView domain={d} />
      ) : (
        <Card>
          <EmptyState
            icon={<Globe />}
            title="Domain not found"
            action={
              <Link to={`/o/${orgId}/domains`}>
                <Button>
                  <ArrowLeft /> Domains
                </Button>
              </Link>
            }
          >
            It may have been deleted, or it belongs to another organization.
          </EmptyState>
        </Card>
      )}
    </>
  )
}

function DomainView({ domain: d }: { domain: Domain }) {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const dns = useQuery({
    queryKey: ['dns', orgId, d.id],
    queryFn: () => api.get<DNSCheck>(`${base}/domains/${d.id}/dns`),
    staleTime: 5 * 60_000,
  })
  const q = qs({ from: f.from, to: f.to, domain_id: d.id })
  const series = useQuery({
    queryKey: ['stats-timeseries', orgId, q],
    queryFn: () => api.get<TimeseriesPoint[]>(`${base}/stats/timeseries${q}`),
  })
  const history = useInfiniteQuery({
    queryKey: ['dns-history', orgId, d.id],
    queryFn: ({ pageParam }) =>
      api.get<DNSChange[]>(`${base}/domains/${d.id}/dns/history${qs({ limit: historyPage, before: pageParam })}`),
    initialPageParam: '',
    getNextPageParam: (last) => (last.length === historyPage ? String(last[last.length - 1].id) : undefined),
  })
  const changes = useMemo(() => history.data?.pages.flat() ?? [], [history.data])
  // First values are when RuaLens started checking, not changes.
  const markers = useMemo<ChartMarker[]>(
    () => changes.filter((c) => c.previous !== null).map((c) => ({ day: c.changed_at.slice(0, 10), label: recordLabel(c) })),
    [changes],
  )
  const policy = dns.data?.dmarc.tags?.p

  return (
    <>
      <PageHeader
        breadcrumb={[{ label: 'Domains', to: `/o/${orgId}/domains` }, { label: d.name }]}
        title={d.name}
        description={`Added ${fmtDate(d.created_at)} · last report ${d.last_report_at ? fmtRelative(d.last_report_at) : 'never'}`}
        actions={
          <>
            <Filters domains={false} />
            <Link to={`/o/${orgId}?domain=${d.id}`}>
              <Button>
                <BarChart3 className="size-4" /> Dashboard
              </Button>
            </Link>
          </>
        }
      />
      <div className="space-y-5">
        <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
          <Card>
            <CardHeader title="Overview" description={f.period.label} />
            <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-3 px-4 py-3 text-sm">
              <DescItem label="Policy (p)">
                {dns.isPending ? (
                  <span className="text-ink-3">…</span>
                ) : policy ? (
                  <Badge tone={policyTone(policy)} icon={false}>
                    {policy}
                  </Badge>
                ) : (
                  <Badge tone="critical">no DMARC record</Badge>
                )}
              </DescItem>
              <DescItem label="Subdomains (sp)">{dns.data?.dmarc.tags?.sp ?? (policy ? `${policy} (inherited)` : '–')}</DescItem>
              <DescItem label="Messages">{fmtNumber(d.messages_30d)}</DescItem>
              <DescItem label="DMARC pass">
                {d.messages_30d ? (
                  <RateBar value={ratio(d.compliant_30d, d.messages_30d)} label={fmtPercent(d.compliant_30d, d.messages_30d)} />
                ) : (
                  <span className="text-ink-3">no reports</span>
                )}
              </DescItem>
            </dl>
          </Card>
          <Card>
            <CardHeader title="Pass rates" description="Share of messages passing, per day; dashed lines mark DNS changes" />
            <div className="p-4">
              {series.error ? (
                <ErrorBox error={series.error} />
              ) : !series.data ? (
                <Spinner />
              ) : series.data.some((p) => p.messages > 0) ? (
                <RatesChart data={series.data} markers={markers} />
              ) : (
                <EmptyState icon={<BarChart3 className="size-8" />} title="No reports in this period" />
              )}
            </div>
          </Card>
        </div>
        <Card>
          <CardHeader
            title="DNS records"
            description="Looked up live from public DNS"
            actions={
              <Button size="sm" loading={dns.isFetching} onClick={() => void dns.refetch()}>
                <RefreshCw className="size-4" /> Check again
              </Button>
            }
          />
          {dns.isPending ? (
            <Spinner label="Looking up records…" />
          ) : dns.error ? (
            <div className="p-4">
              <ErrorBox error={dns.error} />
            </div>
          ) : (
            <div className="grid gap-x-8 gap-y-6 p-4 lg:grid-cols-2">
              <RecordSection title="DMARC" name={`_dmarc.${dns.data.domain}`} rec={dns.data.dmarc} />
              <RecordSection title="SPF" name={dns.data.domain} rec={dns.data.spf} />
            </div>
          )}
        </Card>
        <RolloutCard domainId={d.id} liveRecords={dns.data?.dmarc.records} />
        <SPFCard domainId={d.id} />
        {dns.data && (
          <>
            <DKIMCard domainId={d.id} domain={dns.data.domain} keys={dns.data.dkim} />
            <div className="grid gap-5 lg:grid-cols-2">
              {dns.data.mta_sts && <MTASTSCard domain={dns.data.domain} check={dns.data.mta_sts} />}
              <TLSCard domainId={d.id} domain={dns.data.domain} check={dns.data.mta_sts} />
              {dns.data.bimi && <BIMICard domain={dns.data.domain} check={dns.data.bimi} />}
            </div>
          </>
        )}
        <Card>
          <CardHeader title="Change history" description="DNS record changes found by the periodic checks" />
          {history.isPending ? (
            <Spinner />
          ) : history.error ? (
            <div className="p-4">
              <ErrorBox error={history.error} />
            </div>
          ) : changes.length === 0 ? (
            <EmptyState icon={<History className="size-8" />} title="No checks yet">
              Records are checked every few hours; changes appear here.
            </EmptyState>
          ) : (
            <>
              <ol className="divide-y divide-line">
                {changes.map((c) => (
                  <ChangeItem key={c.id} change={c} />
                ))}
              </ol>
              {history.hasNextPage && (
                <div className="border-t border-line p-3 text-center">
                  <Button size="sm" loading={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>
                    Show older changes
                  </Button>
                </div>
              )}
            </>
          )}
        </Card>
      </div>
    </>
  )
}

const historyPage = 20

const recordLabel = (c: DNSChange) => (c.name ? `${c.label} ${c.name}` : c.label)

function ChangeItem({ change: c }: { change: DNSChange }) {
  const prev = c.previous ?? []
  const removed = prev.filter((r) => !c.current.includes(r))
  const added = c.current.filter((r) => !prev.includes(r))
  const [what, tone]: [string, Tone] =
    c.previous === null
      ? ['First seen', 'neutral']
      : c.current.length === 0
        ? ['Removed', 'warning']
        : prev.length === 0
          ? ['Published', 'good']
          : ['Changed', 'info']
  return (
    <li className="px-4 py-3">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <span className="text-sm font-semibold">{recordLabel(c)}</span>
        <Badge tone={tone}>{what}</Badge>
        <span className="ml-auto text-xs text-ink-3">{fmtDateTime(c.changed_at)}</span>
      </div>
      {c.previous === null ? (
        c.current.length === 0 ? (
          <p className="text-sm text-ink-3">No record published.</p>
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
  const Icon = kind === 'added' ? Plus : kind === 'removed' ? Minus : null
  return (
    <div
      className={
        'mb-1 flex items-start gap-2 rounded-md bg-surface-2 p-2 font-mono text-xs ' +
        (kind === 'added' ? 'text-good-ink' : kind === 'removed' ? 'text-critical-ink' : '')
      }
    >
      {Icon && <Icon className="mt-px size-3.5 shrink-0" aria-label={kind} />}
      <span className={'min-w-0 break-all whitespace-pre-wrap' + (kind === 'removed' ? ' line-through decoration-1' : '')}>{text}</span>
    </div>
  )
}

function RecordSection({ title, name, rec }: { title: string; name: string; rec: DNSRecordCheck }) {
  return (
    <section className="min-w-0">
      <div className="mb-2 flex items-center justify-between">
        <h3 className="text-sm font-semibold">{title}</h3>
        {rec.findings.length === 0 ? (
          <Badge tone="good">OK</Badge>
        ) : (
          <span className="text-xs text-ink-3">
            {rec.findings.length} {rec.findings.length === 1 ? 'finding' : 'findings'}
          </span>
        )}
      </div>
      <p className="mb-1 text-xs break-all text-ink-3">TXT {name}</p>
      {rec.records.length === 0 && <p className="mb-2 text-sm text-ink-3">No record published.</p>}
      {rec.records.map((r) => (
        <pre key={r} className="mb-2 overflow-x-auto rounded-md bg-surface-2 p-2 font-mono text-xs whitespace-pre-wrap break-all">
          {r}
        </pre>
      ))}
      <Findings findings={rec.findings} name={name} />
    </section>
  )
}
