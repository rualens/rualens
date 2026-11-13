import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, BarChart3, Globe, RefreshCw } from 'lucide-react'
import { Link, useParams } from 'react-router'

import { RatesChart } from '../components/StatsCharts'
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
import { daysAgo, fmtDate, fmtNumber, fmtPercent, fmtRelative, policyTone, ratio } from '../lib/format'
import { useDomains, useOrg } from '../lib/hooks'
import type { DNSCheck, DNSRecordCheck, Domain, TimeseriesPoint } from '../lib/types'

const days = 30

export default function DomainDetailPage() {
  const { domainId = '' } = useParams()
  const { orgId } = useOrg()
  const domains = useDomains()

  if (domains.isPending) return <Spinner />
  if (domains.error) return <ErrorBox error={domains.error} />
  const d = domains.data.find((x) => x.id === domainId)

  return (
    <>
      <Link to={`/o/${orgId}/domains`} className="mb-3 inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink">
        <ArrowLeft className="size-4" /> Domains
      </Link>
      {d ? (
        <DomainView domain={d} />
      ) : (
        <Card>
          <EmptyState icon={<Globe className="size-8" />} title="Domain not found">
            It may have been deleted, or it belongs to another organization.
          </EmptyState>
        </Card>
      )}
    </>
  )
}

function DomainView({ domain: d }: { domain: Domain }) {
  const { orgId, base } = useOrg()
  const dns = useQuery({
    queryKey: ['dns', orgId, d.id],
    queryFn: () => api.get<DNSCheck>(`${base}/domains/${d.id}/dns`),
    staleTime: 5 * 60_000,
  })
  const q = qs({ from: daysAgo(days - 1), to: daysAgo(0), domain_id: d.id })
  const series = useQuery({
    queryKey: ['stats-timeseries', orgId, q],
    queryFn: () => api.get<TimeseriesPoint[]>(`${base}/stats/timeseries${q}`),
  })
  const policy = dns.data?.dmarc.tags?.p

  return (
    <>
      <PageHeader
        title={d.name}
        description={`Added ${fmtDate(d.created_at)} · last report ${d.last_report_at ? fmtRelative(d.last_report_at) : 'never'}`}
        actions={
          <Link to={`/o/${orgId}?domain=${d.id}`}>
            <Button>
              <BarChart3 className="size-4" /> Dashboard
            </Button>
          </Link>
        }
      />
      <div className="space-y-5">
        <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
          <Card>
            <CardHeader title="Overview" description={`Last ${days} days`} />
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
            <CardHeader title="Pass rates" description="Share of messages passing, per day" />
            <div className="p-4">
              {series.error ? (
                <ErrorBox error={series.error} />
              ) : !series.data ? (
                <Spinner />
              ) : series.data.some((p) => p.messages > 0) ? (
                <RatesChart data={series.data} />
              ) : (
                <EmptyState icon={<BarChart3 className="size-8" />} title={`No reports in the last ${days} days`} />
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
      </div>
    </>
  )
}

const severityTone: Record<string, Tone> = { error: 'critical', warning: 'warning', info: 'info' }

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
      <ul className="space-y-1.5">
        {rec.findings.map((f) => (
          <li key={f.message} className="flex items-start gap-2 text-sm">
            <Badge tone={severityTone[f.severity]}>{f.severity}</Badge>
            <span className="text-ink-2">{f.message}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
