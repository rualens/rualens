import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import {
  ArrowRight,
  Bell,
  BellOff,
  CircleCheck,
  FileDiff,
  Hourglass,
  Inbox,
  LockKeyholeOpen,
  MailX,
  Rocket,
  Send,
  ShieldAlert,
  SlidersHorizontal,
  TrendingDown,
  type LucideIcon,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'

import { CopyButton } from '../components/CopyButton'
import { ListToolbar } from '../components/DataTable'
import { Badge, Button, Card, DescItem, EmptyState, ErrorBox, PageHeader, Pagination, Segmented, Select, Spinner } from '../components/ui'
import { ButtonBase } from '../components/ui/button'
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader } from '../components/ui/sheet'
import {
  alertDescriptions,
  alertDetails,
  alertObject,
  alertParams,
  alertSeverity,
  alertStory,
  alertTarget,
  alertTypeLabel,
  alertTypes,
} from '../lib/alerts'
import { api, qs } from '../lib/api'
import { fmtDate, fmtDateTime, fmtNumber, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { sourceKindLabels } from '../lib/sources'
import { tlsResultLabel } from '../lib/tls'
import type {
  Alert,
  AlertRule,
  AuthResult,
  DNSChangeDetails,
  MissingReportsDetails,
  NewSenderDetails,
  Page,
  PassRateDropDetails,
  RolloutReadyDetails,
  SourceFailureDetails,
  TLSFailureDetails,
} from '../lib/types'

const typeIcons: Record<string, LucideIcon> = {
  new_failing_sender: ShieldAlert,
  pass_rate_drop: TrendingDown,
  missing_reports: MailX,
  source_failure: Inbox,
  dns_change: FileDiff,
  rollout_ready: Rocket,
  tls_failures: LockKeyholeOpen,
}

type Segment = 'open' | 'resolved' | 'all'

/** useAlertCount counts the alerts in a state, for the segments. */
function useAlertCount(state: string, type: string) {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['alerts', orgId, 'count', state, type],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts${qs({ state, type, limit: 1 })}`),
    select: (p) => p.total,
  })
}

export default function AlertsPage() {
  const { orgId, base } = useOrg()
  const [params, setParams] = useSearchParams()
  const drawer = useDialogParam('alert')
  const segment: Segment = params.get('state') === 'resolved' ? 'resolved' : params.get('state') === 'all' ? 'all' : 'open'
  const type = params.get('type') ?? ''
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const q = qs({ state: segment === 'all' ? '' : segment, type, limit, offset })
  const alerts = useQuery({
    queryKey: ['alerts', orgId, q],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts${q}`),
    placeholderData: (prev) => prev,
  })
  const open = useAlertCount('open', type)
  const resolved = useAlertCount('resolved', type)
  const counts: Record<Segment, number | undefined> = {
    open: open.data,
    resolved: resolved.data,
    all: open.data !== undefined && resolved.data !== undefined ? open.data + resolved.data : undefined,
  }

  const update = (key: string, value: string) => {
    const p = new URLSearchParams(params)
    if (value) p.set(key, value)
    else p.delete(key)
    if (key !== 'offset') p.delete('offset')
    setParams(p, { replace: true })
  }
  const items = alerts.data?.items ?? []
  const segments = (
    <Segmented<Segment>
      label="Show alerts"
      value={segment}
      onChange={(v) => update('state', v === 'open' ? '' : v)}
      options={(
        [
          ['open', 'Open'],
          ['resolved', 'Resolved'],
          ['all', 'All'],
        ] as const
      ).map(([value, label]) => ({
        value,
        label: (
          <>
            {label}
            {counts[value] !== undefined && <span className="num ml-1 text-ink-3">{fmtNumber(counts[value])}</span>}
          </>
        ),
      }))}
    />
  )

  return (
    <>
      <PageHeader
        title="Alerts"
        description="Raised by your alert rules. They resolve on their own when the condition clears."
        actions={
          <ButtonBase asChild variant="secondary">
            <Link to={`/o/${orgId}/settings/alerts`}>
              <SlidersHorizontal className="size-4" aria-hidden /> Alert rules
            </Link>
          </ButtonBase>
        }
      />
      {/* The segments sit beside the toolbar, so they stay visible on phones where it folds its filters into a sheet. */}
      <div className="flex flex-wrap items-start gap-x-3">
        <div className="mb-2 sm:mb-3">{segments}</div>
        <div className="min-w-0 flex-1 basis-60">
          <ListToolbar active={type ? 1 : 0} onReset={() => update('type', '')}>
            <Select aria-label="Type" value={type} onChange={(e) => update('type', e.target.value)} className="max-w-56">
              <option value="">All types</option>
              {Object.entries(alertTypes).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </Select>
          </ListToolbar>
        </div>
      </div>
      {alerts.error && <ErrorBox error={alerts.error} />}
      <Card>
        {alerts.isPending ? (
          <Spinner />
        ) : items.length === 0 ? (
          segment === 'open' && !type ? (
            <EmptyState icon={<CircleCheck />} title="No open alerts">
              Alerts open when a rule fires, for example when a new sender fails DMARC or a domain stops receiving reports, and resolve
              on their own when the condition clears.
            </EmptyState>
          ) : (
            <EmptyState icon={<BellOff />} title={type ? `No ${segment === 'all' ? '' : `${segment} `}${alertTypeLabel(type).toLowerCase()} alerts` : 'No alerts'} />
          )
        ) : (
          <>
            <ul>
              {items.map((a) => (
                <AlertRow key={a.id} a={a} onOpen={() => drawer.open(a.id)} />
              ))}
            </ul>
            <Pagination
              offset={offset}
              limit={limit}
              total={alerts.data?.total ?? 0}
              onChange={(o) => update('offset', o ? String(o) : '')}
              onLimitChange={(n) => update('limit', n === 50 ? '' : String(n))}
            />
          </>
        )}
      </Card>
      <AlertSheet id={drawer.value} listed={items.find((a) => a.id === drawer.value)} onClose={drawer.close} />
    </>
  )
}

/** SeverityIcon shows an alert type's icon, colored by severity while the alert is open. */
function SeverityIcon({ a }: { a: Alert }) {
  const Icon = typeIcons[a.type] ?? Bell
  const tone = a.state === 'open' ? (alertSeverity[a.type] ?? 'info') : 'neutral'
  return (
    <span
      className={clsx(
        'grid size-8 shrink-0 place-items-center rounded-md',
        tone === 'critical' && 'bg-critical-soft text-critical-ink',
        tone === 'warning' && 'bg-warning-soft text-warning-ink',
        (tone === 'info' || tone === 'neutral') && 'bg-surface-2 text-ink-2',
      )}
    >
      <Icon className="size-4" aria-hidden />
    </span>
  )
}

const StateBadge = ({ a }: { a: Alert }) =>
  a.state === 'open' ? <Badge tone={alertSeverity[a.type] ?? 'info'}>Open</Badge> : <Badge tone="good">Resolved</Badge>

function AlertRow({ a, onOpen }: { a: Alert; onOpen: () => void }) {
  const object = alertObject(a)
  return (
    <li className="border-t border-line first:border-t-0">
      <button
        type="button"
        onClick={onOpen}
        className="flex w-full items-start gap-3 px-5 py-3.5 text-left hover:bg-surface-2/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent sm:items-center"
      >
        <SeverityIcon a={a} />
        <span className="min-w-0 flex-1">
          <span className="block text-sm font-medium [overflow-wrap:anywhere]">{a.summary}</span>
          <span className="mt-0.5 block text-[13px] text-ink-3">
            {alertTypeLabel(a.type)}
            {object && ` · ${object}`} ·{' '}
            <span title={fmtDateTime(a.resolved_at ?? a.opened_at)}>
              {a.resolved_at ? `resolved ${fmtRelative(a.resolved_at)}` : `opened ${fmtRelative(a.opened_at)}`}
            </span>
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          <StateBadge a={a} />
          <span className="hidden h-8 items-center rounded-md border border-line px-3 text-xs font-medium sm:inline-flex">Details</span>
        </span>
      </button>
    </li>
  )
}

/** AlertSheet explains one alert: what happened, the evidence, the rule and its timeline. */
function AlertSheet({ id, listed, onClose }: { id: string | null; listed?: Alert; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const alert = useQuery({
    queryKey: ['alert', orgId, id],
    queryFn: () => api.get<Alert>(`${base}/alerts/${id}`),
    enabled: !!id,
    initialData: listed,
  })
  const rules = useQuery({ queryKey: ['alert-rules', orgId], queryFn: () => api.get<AlertRule[]>(`${base}/alert-rules`), enabled: !!id })
  const a = alert.data
  const rule = a && rules.data?.find((r) => r.type === a.type)
  const target = a && alertTarget(orgId, a)

  return (
    <Sheet open={!!id} onOpenChange={(o) => !o && onClose()}>
      <SheetContent aria-describedby={undefined}>
        {!a ? (
          <>
            <SheetHeader title="Alert" />
            <SheetBody>{alert.error ? <ErrorBox error={alert.error} /> : <Spinner />}</SheetBody>
          </>
        ) : (
          <>
            <SheetHeader
              title={a.summary}
              description={[alertTypeLabel(a.type), alertObject(a)].filter(Boolean).join(' · ')}
              icon={<SeverityIcon a={a} />}
            />
            <SheetBody className="space-y-6">
              <div className="flex flex-wrap items-center gap-2 text-xs text-ink-3">
                <StateBadge a={a} />
                <span title={fmtDateTime(a.resolved_at ?? a.opened_at)}>
                  {a.resolved_at ? `Resolved ${fmtRelative(a.resolved_at)}` : `Opened ${fmtRelative(a.opened_at)}`}
                </span>
              </div>
              <Section title="What happened">
                <p className="text-sm">{alertStory(a)}</p>
              </Section>
              <Evidence a={a} params={(rule?.params ?? {}) as Record<string, number>} />
              <Section title="Rule">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1 basis-60">
                    <p className="text-sm font-medium">{alertTypeLabel(a.type)}</p>
                    <p className="text-xs text-ink-3">{alertDescriptions[a.type]}</p>
                    {rule && (alertParams[a.type] ?? []).length > 0 && (
                      <div className="mt-2 flex flex-wrap gap-1.5">
                        {(alertParams[a.type] ?? []).map((f) => (
                          <span key={f.key} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                            {f.label}: <span className="num">{fmtNumber((rule.params as Record<string, number>)[f.key])}</span>
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                  <ButtonBase asChild variant="secondary" size="sm">
                    <Link to={`/o/${orgId}/settings/alerts?rule=${a.type}`}>
                      <SlidersHorizontal className="size-3.5" aria-hidden /> Edit rule
                    </Link>
                  </ButtonBase>
                </div>
              </Section>
              <Timeline a={a} rule={rule} />
            </SheetBody>
            <SheetFooter>
              <Button variant="ghost" onClick={onClose}>
                Close
              </Button>
              {target && (
                <ButtonBase asChild variant="primary">
                  <Link to={target.to}>
                    {target.label} <ArrowRight className="size-4" aria-hidden />
                  </Link>
                </ButtonBase>
              )}
            </SheetFooter>
          </>
        )}
      </SheetContent>
    </Sheet>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2 text-xs font-medium tracking-wide text-ink-3 uppercase">{title}</h3>
      {children}
    </section>
  )
}

const threshold = (v: number | undefined, unit = '') => (v === undefined ? '' : ` (threshold ${fmtNumber(v)}${unit})`)
const pct = (n: number) => `${n.toFixed(1)}%`
const day = (s: string) => fmtDate(`${s}T12:00:00Z`)

/** AuthResults lists DKIM or SPF results with whether each aligns with the From domain. */
function AuthResults({ results }: { results?: AuthResult[] }) {
  if (!results?.length) return <span className="text-ink-3">None reported</span>
  return (
    <ul className="space-y-1">
      {results.map((r) => (
        <li key={`${r.domain}/${r.result}/${r.selector ?? ''}`} className="flex flex-wrap items-center gap-1.5 [overflow-wrap:anywhere]">
          <span className="font-mono text-xs">{r.domain || '–'}</span>
          <Badge tone={r.result === 'pass' ? (r.aligned ? 'good' : 'warning') : 'critical'}>
            {r.result}
            {r.result === 'pass' && !r.aligned && ', not aligned'}
          </Badge>
          <span className="num text-xs text-ink-3">{fmtNumber(r.messages)}</span>
        </li>
      ))}
    </ul>
  )
}

/** Evidence shows the facts behind an alert, by type. */
function Evidence({ a, params }: { a: Alert; params: Record<string, number> }) {
  let rows: [string, ReactNode][] = []
  let extra: ReactNode = null
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      rows = [
        [
          'IP address',
          <span key="ip" className="inline-flex items-center gap-1.5">
            <span className="font-mono text-xs">{d.ip}</span>
            <CopyButton text={d.ip} />
          </span>,
        ],
        ['Reverse DNS', d.ptr || <span key="none" className="text-ink-3">None</span>],
        ['Network', [d.asn && `AS${d.asn}`, d.as_org, d.country].filter(Boolean).join(' · ') || <span key="none" className="text-ink-3">Unknown</span>],
        ['Day', day(d.day)],
        ['Failing messages', `${fmtNumber(d.messages)}${threshold(params.min_messages)}`],
        ['Domains', d.domains.join(', ')],
        ['DKIM', <AuthResults key="dkim" results={d.dkim} />],
        ['SPF', <AuthResults key="spf" results={d.spf} />],
      ]
      break
    }
    case 'pass_rate_drop': {
      const d = alertDetails<PassRateDropDetails>(a)
      rows = [
        ['Day', day(d.day)],
        ['Pass rate', `${pct(d.pass_rate)} of ${fmtNumber(d.messages)} messages`],
        ['Previous 7 days', `${pct(d.baseline_rate)} of ${fmtNumber(d.baseline_messages)} messages`],
        [
          'Drop',
          <>
            <span className="num text-critical-ink">−{(d.baseline_rate - d.pass_rate).toFixed(1)} pt</span>
            {threshold(params.drop_points, ' pt')}
          </>,
        ],
      ]
      break
    }
    case 'missing_reports': {
      const d = alertDetails<MissingReportsDetails>(a)
      const days = Math.floor((Date.parse(a.resolved_at ?? a.opened_at) - Date.parse(d.last_report_end)) / 86_400_000)
      rows = [
        ['Domain', d.domain],
        ['Last report covers', fmtDate(d.last_report_end)],
        [a.resolved_at ? 'Days without reports' : 'Days without reports when opened', `${fmtNumber(days)}${threshold(params.days)}`],
      ]
      break
    }
    case 'source_failure': {
      const d = alertDetails<SourceFailureDetails>(a)
      rows = [
        ['Source', `${d.name} · ${sourceKindLabels[d.kind] ?? d.kind}`],
        ['Last error', <span key="error" className="text-critical-ink [overflow-wrap:anywhere]">{d.last_error}</span>],
        ['Last check', fmtDateTime(d.last_run_at)],
        ['Last success', d.last_success_at ? fmtDateTime(d.last_success_at) : 'Never'],
        ['Threshold', `${fmtNumber(params.hours ?? 0)} hours without a successful fetch`],
      ]
      break
    }
    case 'dns_change': {
      const d = alertDetails<DNSChangeDetails>(a)
      rows = [
        ['Record', `${d.record_type.toUpperCase()}${d.name ? ` ${d.name}` : ''} · ${d.domain}`],
        ['Changed at', fmtDateTime(d.changed_at)],
      ]
      extra = (
        <pre className="overflow-x-auto rounded-md bg-surface-2 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">
          {d.previous.map((r) => (
            <span key={`-${r}`} className="block text-critical-ink">
              − {r}
            </span>
          ))}
          {d.current.map((r) => (
            <span key={`+${r}`} className="block text-good-ink">
              + {r}
            </span>
          ))}
        </pre>
      )
      break
    }
    case 'rollout_ready': {
      const d = alertDetails<RolloutReadyDetails>(a)
      rows = [
        ['Domain', d.domain],
        ['Next step', `p=${d.next.policy}${d.next.pct < 100 ? `, pct=${d.next.pct}` : ''}`],
      ]
      if (d.record) {
        extra = (
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-ink-3">
                Publish this {d.record.type} record at <span className="font-mono">{d.record.name}</span>
              </span>
              <CopyButton text={d.record.value} />
            </div>
            <pre className="rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{d.record.value}</pre>
          </div>
        )
      }
      break
    }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      rows = [
        ['Day', day(d.day)],
        ['Failed sessions', `${fmtNumber(d.failed)} of ${fmtNumber(d.sessions)} (${pct(d.failure_rate)})${threshold(params.failure_percent, '%')}`],
        [
          'Failures',
          <ul key="failures" className="space-y-0.5">
            {d.results.map((r) => (
              <li key={r.result_type}>
                {tlsResultLabel(r.result_type)} <span className="num text-ink-3">{fmtNumber(r.sessions)}</span>
              </li>
            ))}
          </ul>,
        ],
      ]
      break
    }
  }
  if (!rows.length && !extra) return null
  return (
    <Section title="Evidence">
      <div className="space-y-3">
        {rows.length > 0 && (
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 text-sm">
            {rows.map(([label, value]) => (
              <DescItem key={label} label={label}>
                {value}
              </DescItem>
            ))}
          </dl>
        )}
        {extra}
      </div>
    </Section>
  )
}

/** Timeline lists when the alert opened, who was notified, and when it resolved. */
function Timeline({ a, rule }: { a: Alert; rule?: AlertRule }) {
  const { orgId, canAdmin } = useOrg()
  const sentOpen = a.notifications.some((n) => n.state === 'open')
  type Step = { at: string; icon: LucideIcon; title: string; detail: ReactNode }
  const steps: Step[] = [{ at: a.opened_at, icon: Bell, title: 'Opened', detail: fmtDateTime(a.opened_at) }]
  for (const n of a.notifications) {
    steps.push({
      at: n.at,
      icon: Send,
      title: n.state === 'open' ? 'Notified' : 'Resolution notified',
      detail: `${fmtDateTime(n.at)} · ${n.channels.join(', ')}`,
    })
  }
  if (!sentOpen && rule && rule.channel_ids.length === 0) {
    steps.push({
      at: a.opened_at,
      icon: Send,
      title: 'Not sent',
      detail: (
        <>
          No notification channel is set for this rule.{' '}
          {canAdmin && (
            <Link to={`/o/${orgId}/settings/alerts?rule=${a.type}`} className="text-ink underline decoration-line-strong underline-offset-2">
              Choose channels
            </Link>
          )}
        </>
      ),
    })
  }
  if (a.resolved_at) {
    steps.push({ at: a.resolved_at, icon: CircleCheck, title: 'Resolved', detail: `${fmtDateTime(a.resolved_at)} · the condition cleared` })
  }
  // In time order; a notification follows the change it reports, so ties keep the order above.
  steps.sort((x, y) => Date.parse(x.at) - Date.parse(y.at))
  if (!a.resolved_at) {
    steps.push({ at: '', icon: Hourglass, title: 'Still open', detail: 'It resolves on its own when the condition clears.' })
  }
  return (
    <Section title="Timeline">
      <ol className="space-y-3">
        {steps.map((s, i) => (
          <li key={i} className="flex gap-3">
            <span className="grid size-7 shrink-0 place-items-center rounded-full bg-surface-2 text-ink-2">
              <s.icon className="size-3.5" aria-hidden />
            </span>
            <div className="min-w-0 pt-0.5">
              <p className="text-sm font-medium">{s.title}</p>
              <p className="text-xs text-ink-3 [overflow-wrap:anywhere]">{s.detail}</p>
            </div>
          </li>
        ))}
      </ol>
    </Section>
  )
}
