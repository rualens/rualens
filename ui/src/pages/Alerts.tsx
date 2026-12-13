import { useQuery } from '@tanstack/react-query'
import {
  ArrowRight,
  Bell,
  BellOff,
  CircleCheck,
  Hourglass,
  Send,
  SlidersHorizontal,
  type LucideIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'

import { AlertIcon } from '../components/AlertIcon'
import { CopyButton } from '../components/CopyButton'
import { ListToolbar, SearchInput } from '../components/DataTable'
import { Badge, Button, Card, DescItem, EmptyState, ErrorBox, PageHeader, Pagination, Segmented, Select, Spinner } from '../components/ui'
import { ButtonBase } from '../components/ui/button'
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader } from '../components/ui/sheet'
import {
  alertDescription,
  alertDetails,
  alertObject,
  alertParams,
  alertSeverity,
  alertStory,
  alertSummary,
  alertTarget,
  alertTypeLabel,
  alertTypes,
} from '../lib/alerts'
import { api, qs } from '../lib/api'
import { fmtDate, fmtDateTime, fmtDecimal, fmtNumber, fmtRate, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import i18n, { msg } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import { sourceKindLabel } from '../lib/sources'
import { onboardingProblem } from '../lib/onboarding'
import { tlsResultLabel } from '../lib/tls'
import type {
  Alert,
  AlertRule,
  AuthResult,
  DKIMRotationDetails,
  DNSChangeDetails,
  FirstReportDetails,
  MissingReportsDetails,
  NewSenderDetails,
  Page,
  PassRateDropDetails,
  RolloutReadyDetails,
  SourceFailureDetails,
  TokenExpiryDetails,
  TLSFailureDetails,
} from '../lib/types'

type Segment = 'open' | 'resolved' | 'all'

/** useAlertCount counts the alerts in a state, for the segments. */
function useAlertCount(state: string, type: string, search: string) {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['alerts', orgId, 'count', state, type, search],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts${qs({ state, type, q: search, limit: 1 })}`),
    select: (p) => p.total,
  })
}

export default function AlertsPage() {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const [params, setParams] = useSearchParams()
  const drawer = useDialogParam('alert')
  const segment: Segment = params.get('state') === 'resolved' ? 'resolved' : params.get('state') === 'all' ? 'all' : 'open'
  const type = params.get('type') ?? ''
  const search = params.get('q') ?? ''
  const [searchInput, setSearchInput] = useState(search)
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const q = qs({ state: segment === 'all' ? '' : segment, type, q: search, limit, offset })
  const alerts = useQuery({
    queryKey: ['alerts', orgId, q],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts${q}`),
    placeholderData: (prev) => prev,
  })
  const open = useAlertCount('open', type, search)
  const resolved = useAlertCount('resolved', type, search)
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
      label={t('alertsPage.show')}
      value={segment}
      onChange={(v) => update('state', v === 'open' ? '' : v)}
      options={(
        [
          ['open', msg('alertsPage.open')],
          ['resolved', msg('alertsPage.resolved')],
          ['all', msg('alertsPage.all')],
        ] as const
      ).map(([value, label]) => ({ value, label: t(label), count: counts[value] }))}
    />
  )

  return (
    <>
      <PageHeader
        title={t('nav.alerts')}
        description={t('alertsPage.description')}
        actions={
          <ButtonBase asChild variant="secondary">
            <Link to={`/o/${orgId}/settings/alerts`}>
              <SlidersHorizontal className="size-4" aria-hidden /> {t('alertsPage.rules')}
            </Link>
          </ButtonBase>
        }
      />
      <ListToolbar
        active={(type ? 1 : 0) + (search ? 1 : 0)}
        onReset={() => {
          setSearchInput('')
          setParams(segment === 'open' ? {} : { state: segment }, { replace: true })
        }}
        search={
          <SearchInput
            label={t('alertsPage.search')}
            placeholder={t('alertsPage.searchPlaceholder')}
            value={searchInput}
            onChange={setSearchInput}
            onCommit={(v) => update('q', v)}
          />
        }
        segments={segments}
      >
        <Select aria-label={t('alertsPage.type')} value={type} onChange={(e) => update('type', e.target.value)} className="max-w-56">
          <option value="">{t('alertsPage.allTypes')}</option>
          {alertTypes.map((value) => (
            <option key={value} value={value}>
              {alertTypeLabel(value)}
            </option>
          ))}
        </Select>
      </ListToolbar>
      {alerts.error && <ErrorBox error={alerts.error} />}
      <Card>
        {alerts.isPending ? (
          <Spinner />
        ) : items.length === 0 ? (
          segment === 'open' && !type && !search ? (
            <EmptyState icon={<CircleCheck />} title={t('alertsPage.noOpen')}>
              {t('alertsPage.noOpenHelp')}
            </EmptyState>
          ) : (
            <EmptyState
              icon={<BellOff />}
              title={
                type
                  ? t(segment === 'open' ? 'alertsPage.noneOpenOfType' : segment === 'resolved' ? 'alertsPage.noneResolvedOfType' : 'alertsPage.noneOfType', {
                      type: alertTypeLabel(type),
                    })
                  : t('alertsPage.none')
              }
            />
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
const StateBadge = ({ a }: { a: Alert }) =>
  a.state === 'open' ? <Badge tone={alertSeverity[a.type] ?? 'info'}>{i18n.t('alertsPage.open')}</Badge> : <Badge tone="good">{i18n.t('alertsPage.resolved')}</Badge>

function AlertRow({ a, onOpen }: { a: Alert; onOpen: () => void }) {
  const { t } = useTranslation()
  const object = alertObject(a)
  return (
    <li className="border-t border-line first:border-t-0">
      <button
        type="button"
        onClick={onOpen}
        className="flex w-full items-start gap-3 px-5 py-3.5 text-left hover:bg-surface-2/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent sm:items-center"
      >
        <AlertIcon a={a} />
        <span className="min-w-0 flex-1">
          <span className="block text-sm font-medium [overflow-wrap:anywhere]">{alertSummary(a)}</span>
          <span className="mt-0.5 block text-[13px] text-ink-3">
            {alertTypeLabel(a.type)}
            {object && ` · ${object}`} ·{' '}
            <span title={fmtDateTime(a.resolved_at ?? a.opened_at)}>
              {a.resolved_at ? t('alertsPage.resolvedWhen', { when: fmtRelative(a.resolved_at) }) : t('alertsPage.openedWhen', { when: fmtRelative(a.opened_at) })}
            </span>
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          <StateBadge a={a} />
          <span className="hidden h-8 items-center rounded-md border border-line px-3 text-xs font-medium sm:inline-flex">{t('alertsPage.details')}</span>
        </span>
      </button>
    </li>
  )
}

/** AlertSheet explains one alert: what happened, the evidence, the rule and its timeline. */
function AlertSheet({ id, listed, onClose }: { id: string | null; listed?: Alert; onClose: () => void }) {
  const { t } = useTranslation()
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
            <SheetHeader title={t('alertsPage.alert')} />
            <SheetBody>{alert.error ? <ErrorBox error={alert.error} /> : <Spinner />}</SheetBody>
          </>
        ) : (
          <>
            <SheetHeader
              title={alertSummary(a)}
              description={[alertTypeLabel(a.type), alertObject(a)].filter(Boolean).join(' · ')}
              icon={<AlertIcon a={a} />}
            />
            <SheetBody className="space-y-6">
              <div className="flex flex-wrap items-center gap-2 text-xs text-ink-3">
                <StateBadge a={a} />
                <span title={fmtDateTime(a.resolved_at ?? a.opened_at)}>
                  {a.resolved_at ? t('alertsPage.resolvedAt', { when: fmtRelative(a.resolved_at) }) : t('alertsPage.openedAt', { when: fmtRelative(a.opened_at) })}
                </span>
              </div>
              <Section title={t('alertsPage.whatHappened')}>
                <p className="text-sm">{alertStory(a)}</p>
              </Section>
              <Evidence a={a} params={(rule?.params ?? {}) as Record<string, number>} />
              <Section title={t('alertsPage.rule')}>
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1 basis-60">
                    <p className="text-sm font-medium">{alertTypeLabel(a.type)}</p>
                    <p className="text-xs text-ink-3">{alertDescription(a.type)}</p>
                    {rule && (alertParams[a.type] ?? []).length > 0 && (
                      <div className="mt-2 flex flex-wrap gap-1.5">
                        {(alertParams[a.type] ?? []).map((f) => (
                          <span key={f.key} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                            {t(f.label)}: <span className="num">{fmtNumber((rule.params as Record<string, number>)[f.key])}</span>
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                  <ButtonBase asChild variant="secondary" size="sm">
                    <Link to={`/o/${orgId}/settings/alerts?rule=${a.type}`}>
                      <SlidersHorizontal className="size-3.5" aria-hidden /> {t('alertsPage.editRule')}
                    </Link>
                  </ButtonBase>
                </div>
              </Section>
              <Timeline a={a} rule={rule} />
            </SheetBody>
            <SheetFooter>
              <Button variant="ghost" onClick={onClose}>
                {t('common.close')}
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

const threshold = (v: number | undefined, unit = '') =>
  v === undefined ? '' : ` ${i18n.t('alertsPage.threshold', { value: `${fmtNumber(v)}${unit}` })}`
const pct = (n: number) => fmtRate(n)
const day = (s: string) => fmtDate(`${s}T12:00:00Z`)

/** AuthResults lists DKIM or SPF results with whether each aligns with the From domain. */
function AuthResults({ results }: { results?: AuthResult[] }) {
  const { t } = useTranslation()
  if (!results?.length) return <span className="text-ink-3">{t('alertsPage.noneReported')}</span>
  return (
    <ul className="space-y-1">
      {results.map((r) => (
        <li key={`${r.domain}/${r.result}/${r.selector ?? ''}`} className="flex flex-wrap items-center gap-1.5 [overflow-wrap:anywhere]">
          <span className="font-mono text-xs">{r.domain || '–'}</span>
          <Badge tone={r.result === 'pass' ? (r.aligned ? 'good' : 'warning') : 'critical'}>
            {r.result}
            {r.result === 'pass' && !r.aligned && `, ${t('forensic.detail.notAligned')}`}
          </Badge>
          <span className="num text-xs text-ink-3">{fmtNumber(r.messages)}</span>
        </li>
      ))}
    </ul>
  )
}

/** Evidence shows the facts behind an alert, by type. */
function Evidence({ a, params }: { a: Alert; params: Record<string, number> }) {
  const { t } = useTranslation()
  let rows: [string, ReactNode][] = []
  let extra: ReactNode = null
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      rows = [
        [
          t('alertsPage.ev.ip'),
          <span key="ip" className="inline-flex items-center gap-1.5">
            <span className="font-mono text-xs">{d.ip}</span>
            <CopyButton text={d.ip} />
          </span>,
        ],
        [t('alertsPage.ev.ptr'), d.ptr || <span key="none" className="text-ink-3">{t('health.none')}</span>],
        [
          t('alertsPage.ev.network'),
          [d.asn && `AS${d.asn}`, d.as_org, d.country].filter(Boolean).join(' · ') || <span key="none" className="text-ink-3">{t('alertsPage.ev.unknown')}</span>,
        ],
        [t('alertsPage.ev.day'), day(d.day)],
        [t('alertsPage.ev.failingMessages'), `${fmtNumber(d.messages)}${threshold(params.min_messages)}`],
        [t('alertsPage.ev.domains'), d.domains.join(', ')],
        [t('forensic.authFailure.dkim'), <AuthResults key="dkim" results={d.dkim} />],
        [t('forensic.authFailure.spf'), <AuthResults key="spf" results={d.spf} />],
      ]
      break
    }
    case 'pass_rate_drop': {
      const d = alertDetails<PassRateDropDetails>(a)
      rows = [
        [t('alertsPage.ev.day'), day(d.day)],
        [t('alertsPage.ev.passRate'), t('alertsPage.ev.rateOf', { rate: pct(d.pass_rate), count: d.messages })],
        [t('alertsPage.ev.previous7'), t('alertsPage.ev.rateOf', { rate: pct(d.baseline_rate), count: d.baseline_messages })],
        [
          t('alertsPage.ev.drop'),
          <>
            <span className="num text-critical-ink">−{fmtDecimal(d.baseline_rate - d.pass_rate)} pt</span>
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
        [t('forensic.list.domain'), d.domain],
        [t('alertsPage.ev.lastReportCovers'), fmtDate(d.last_report_end)],
        [a.resolved_at ? t('alerts.param.days') : t('alertsPage.ev.daysWhenOpened'), `${fmtNumber(days)}${threshold(params.days)}`],
      ]
      break
    }
    case 'first_report_missing': {
      const d = alertDetails<FirstReportDetails>(a)
      const days = Math.floor((Date.parse(a.resolved_at ?? a.opened_at) - Date.parse(d.added_at)) / 86_400_000)
      rows = [
        [t('forensic.list.domain'), d.domain],
        [t('alertsPage.ev.addedOn'), fmtDate(d.added_at)],
        [a.resolved_at ? t('alerts.param.days') : t('alertsPage.ev.daysWhenOpened'), `${fmtNumber(days)}${threshold(params.days)}`],
        [
          t('alertsPage.ev.likelyCauses'),
          d.problems.length ? (
            <ul key="causes" className="list-disc space-y-1 pl-4">
              {d.problems.map((p) => (
                <li key={p}>{onboardingProblem(p, d)}</li>
              ))}
            </ul>
          ) : (
            t('alertsPage.ev.noCause')
          ),
        ],
      ]
      extra = <p className="text-xs text-ink-3">{t('alertsPage.ev.fromLastCheck')}</p>
      break
    }
    case 'source_failure': {
      const d = alertDetails<SourceFailureDetails>(a)
      rows = [
        [t('domain.source'), `${d.name} · ${sourceKindLabel(d.kind) ?? d.kind}`],
        [t('alertsPage.ev.lastError'), <span key="error" className="text-critical-ink [overflow-wrap:anywhere]">{d.last_error}</span>],
        [t('alertsPage.ev.lastCheck'), fmtDateTime(d.last_run_at)],
        [t('alertsPage.ev.lastSuccess'), d.last_success_at ? fmtDateTime(d.last_success_at) : t('alertsPage.ev.never')],
        [t('alertsPage.ev.threshold'), t('alertsPage.ev.sourceThreshold', { count: params.hours ?? 0 })],
      ]
      break
    }
    case 'token_expiry': {
      const d = alertDetails<TokenExpiryDetails>(a)
      rows = [
        [t('alertsPage.ev.token'), <span key="token">{d.name} <span className="font-mono text-xs text-ink-3">rl_{d.prefix}_…</span></span>],
        [t('alertsPage.ev.expiresAt'), fmtDateTime(d.expires_at)],
        [t('alertsPage.ev.threshold'), t('alertsPage.ev.tokenThreshold', { count: params.days ?? 0 })],
      ]
      break
    }
    case 'dns_change': {
      const d = alertDetails<DNSChangeDetails>(a)
      rows = [
        [t('alertsPage.ev.record'), `${d.record_type.toUpperCase()}${d.name ? ` ${d.name}` : ''} · ${d.domain}`],
        [t('alertsPage.ev.changedAt'), fmtDateTime(d.changed_at)],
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
        [t('forensic.list.domain'), d.domain],
        [t('alertsPage.ev.nextStep'), `p=${d.next.policy}${d.next.pct < 100 ? `, pct=${d.next.pct}` : ''}`],
      ]
      if (d.record) {
        extra = (
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-ink-3">
                {t('alertsPage.ev.publishAt', { type: d.record.type, name: d.record.name })}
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
        [t('alertsPage.ev.day'), day(d.day)],
        [
          t('tlsReport.failedSessions'),
          `${t('alertsPage.ev.sessionsOf', { failed: d.failed, count: d.sessions, rate: pct(d.failure_rate) })}${threshold(params.failure_percent, '%')}`,
        ],
        [
          t('alertsPage.ev.failures'),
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
    case 'dkim_rotation': {
      const d = alertDetails<DKIMRotationDetails>(a)
      const limit = (key: 'dnsCards.days' | 'dnsCards.months', v: number | undefined) =>
        v === undefined ? '' : ` ${t('alertsPage.threshold', { value: t(key, { count: v }) })}`
      rows = [
        [t('alertsPage.ev.record'), `DKIM ${d.selector} · ${d.domain}`],
        d.reason === 'selector_gone'
          ? [t('alertsPage.ev.lastSeen'), `${fmtDate(d.last_seen ?? '')}${limit('dnsCards.days', params.gone_days)}`]
          : [d.key_changed ? t('alertsPage.ev.keySince') : t('alertsPage.ev.keySinceTracked'), `${fmtDate(d.key_since ?? '')}${limit('dnsCards.months', params.months)}`],
      ]
      break
    }
  }
  if (!rows.length && !extra) return null
  return (
    <Section title={t('alertsPage.evidence')}>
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
  const { t } = useTranslation()
  const { orgId, canAdmin } = useOrg()
  const sentOpen = a.notifications.some((n) => n.state === 'open')
  type Step = { at: string; icon: LucideIcon; title: string; detail: ReactNode }
  const steps: Step[] = [{ at: a.opened_at, icon: Bell, title: t('alertsPage.tl.opened'), detail: fmtDateTime(a.opened_at) }]
  for (const n of a.notifications) {
    steps.push({
      at: n.at,
      icon: Send,
      title: n.state === 'open' ? t('alertsPage.tl.notified') : t('alertsPage.tl.resolutionNotified'),
      detail: `${fmtDateTime(n.at)} · ${n.channels.join(', ')}`,
    })
  }
  if (!sentOpen && rule && rule.channel_ids.length === 0) {
    steps.push({
      at: a.opened_at,
      icon: Send,
      title: t('alertsPage.tl.notSent'),
      detail: (
        <>
          {t('alertsPage.tl.noChannel')}{' '}
          {canAdmin && (
            <Link to={`/o/${orgId}/settings/alerts?rule=${a.type}`} className="text-ink underline decoration-line-strong underline-offset-2">
              {t('alertsPage.tl.chooseChannels')}
            </Link>
          )}
        </>
      ),
    })
  }
  if (a.resolved_at) {
    steps.push({
      at: a.resolved_at,
      icon: CircleCheck,
      title: t('alertsPage.resolved'),
      detail: `${fmtDateTime(a.resolved_at)} · ${t('alertsPage.tl.cleared')}`,
    })
  }
  // In time order; a notification follows the change it reports, so ties keep the order above.
  steps.sort((x, y) => Date.parse(x.at) - Date.parse(y.at))
  if (!a.resolved_at) {
    steps.push({ at: '', icon: Hourglass, title: t('alertsPage.tl.stillOpen'), detail: t('alertsPage.tl.stillOpenHelp') })
  }
  return (
    <Section title={t('alertsPage.timeline')}>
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
