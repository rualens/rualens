import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { ExternalLink, Info, Send, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Link, useLocation } from 'react-router'
import { useTranslation } from 'react-i18next'

import { SuggestedRecord } from '../components/CopyButton'
import { DataTable, ListToolbar, SearchInput } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { ApprovedChip, SenderAvatar, SenderStatus, SenderStatusCell } from '../components/SenderStatus'
import {
  Badge,
  Button,
  Card,
  Delta,
  EmptyState,
  ErrorBox,
  Field,
  Input,
  Kpi,
  Modal,
  PageHeader,
  RateBar,
  CardHeader,
  Segmented,
  Select,
  Spinner,
  type Tone,
} from '../components/ui'
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader } from '../components/ui/sheet'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { failureClassLabel, failureClassTone } from '../lib/failures'
import { explanationText } from '../lib/findings'
import { previousRange } from '../lib/filters'
import { fmtDate, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import i18n, { msg } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import {
  approvalsFor,
  approveTargets,
  senderConcerning,
  senderKindLabel,
  senderSegment,
  senderState,
  type ApproveTarget,
  type SenderSegment,
} from '../lib/senders'
import { columnHelper } from '../lib/table'
import type { ApprovedSender, ApprovedSenderInput, AuthResult, Sender, SenderDetails } from '../lib/types'

const col = columnHelper<Sender>()
const sortOptions = [
  { label: msg('reports.messages'), sorting: [{ id: 'messages', desc: true }] },
  { label: msg('reports.dmarcPass'), sorting: [{ id: 'pass', desc: false }] },
  { label: msg('domains.name'), sorting: [{ id: 'name', desc: false }] },
]

/** useSenders loads the senders of the period and, for the summary deltas, of the period before. */
function useSenders() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [prevFrom, prevTo] = previousRange(f.from, f.to)
  const q = qs(f.query)
  const pq = qs({ ...f.query, from: prevFrom, to: prevTo })
  const get = (query: string) => ({
    queryKey: ['senders', orgId, query],
    queryFn: () => api.get<Sender[]>(`${base}/senders${query}`),
  })
  return { q, current: useQuery(get(q)), previous: useQuery(get(pq)) }
}

const unapprovedFailing = (list: Sender[]) =>
  list.filter((s) => !s.is_approved).reduce((n, s) => n + Math.max(0, senderConcerning(s)), 0)

export default function SendersPage() {
  const { t } = useTranslation()
  const { base, canAdmin } = useOrg()
  const f = useFilters()
  const { q, current, previous } = useSenders()
  const drawer = useDialogParam('sender')
  const [approving, setApproving] = useState<Sender | null>(null)
  const [managing, setManaging] = useState(false)
  const [segment, setSegment] = useState<SenderSegment>('all')
  const [search, setSearch] = useState(() => new URLSearchParams(location.search).get('q') ?? '')
  const [sorting, setSorting] = useState(sortOptions[0].sorting)
  const exportCSV = useExportCSV(`${base}/senders`, q, 'senders')

  const list = useMemo(() => current.data ?? [], [current.data])
  const counts = useMemo(() => {
    const c = { all: list.length, review: 0, passing: 0, approved: 0 }
    for (const s of list) c[senderSegment(s)]++
    return c
  }, [list])
  const rows = useMemo(() => {
    const term = search.trim().toLowerCase()
    return list.filter(
      (s) =>
        (segment === 'all' || senderSegment(s) === segment) &&
        (!term || s.name.toLowerCase().includes(term) || s.key.toLowerCase().includes(term) || s.ips.some((ip) => ip.ip.includes(term))),
    )
  }, [list, search, segment])
  const providerNames = new Map(list.filter((s) => s.provider).map((s) => [s.provider!, s.name]))

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: t('topSenders.sender'),
          meta: { primary: true },
          cell: ({ row: { original: s } }) => <SenderName s={s} />,
        }),
        col.display({ id: 'status', header: t('topSenders.status'), cell: ({ row: { original: s } }) => <SenderStatusCell s={s} /> }),
        col.accessor('messages', { header: t('reports.messages'), meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.accessor((s) => ratio(s.compliant, s.messages), {
          id: 'pass',
          header: t('reports.dmarcPass'),
          cell: ({ row: { original: s } }) => <RateBar value={ratio(s.compliant, s.messages)} label={fmtPercent(s.compliant, s.messages)} />,
        }),
        col.display({
          id: 'dkim',
          header: t('forensic.authFailure.dkim'),
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.dkim_aligned, s.messages, 0)}</span>,
        }),
        col.display({
          id: 'spf',
          header: t('forensic.authFailure.spf'),
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.spf_aligned, s.messages, 0)}</span>,
        }),
        ...(canAdmin
          ? [
              col.display({
                id: 'approve',
                meta: { label: '' },
                cell: ({ row: { original: s } }) => <RowApprove s={s} onApprove={setApproving} />,
              }),
            ]
          : []),
      ]),
    [canAdmin, t],
  )

  const prev = previous.data
  const failingNow = unapprovedFailing(list)
  const change = (cur: number, before?: number) => (before ? ((cur - before) / before) * 100 : undefined)
  const senderChange = change(list.length, prev?.length)
  const failingChange = prev && change(failingNow, unapprovedFailing(prev))

  return (
    <>
      <PageHeader
        title={t('nav.senders')}
        description={t('sendersPage.description')}
        secondary={[
          exportCSV,
          ...(canAdmin ? [{ label: t('sendersPage.approvedSenders'), icon: <ShieldCheck className="size-4" />, onSelect: () => setManaging(true) }] : []),
        ]}
      />
      {current.error && <ErrorBox error={current.error} />}
      {current.isPending ? (
        <Card>
          <Spinner />
        </Card>
      ) : (
        <div className="space-y-3">
          <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
            <Kpi
              label={t('nav.senders')}
              value={fmtNumber(list.length)}
              delta={senderChange !== undefined && <Delta value={senderChange} goodWhenUp={false} neutral />}
              caption={t('sendersPage.ipAddresses', { count: list.reduce((n, s) => n + s.ip_count, 0) })}
            />
            <Kpi
              label={t('sendersPage.needReview')}
              value={fmtNumber(counts.review)}
              tone={counts.review ? 'critical' : undefined}
              caption={t('sendersPage.needReviewHelp')}
            />
            <Kpi
              label={t('senders.approved')}
              value={fmtNumber(counts.approved)}
              caption={counts.approved ? t('sendersPage.approvedHelp') : t('sendersPage.noneYet')}
            />
            <Kpi
              label={t('sendersPage.failingUnapproved')}
              value={fmtNumber(failingNow)}
              delta={failingChange !== undefined && <Delta value={failingChange} goodWhenUp={false} />}
              caption={t('sendersPage.failingUnapprovedHelp')}
            />
          </div>
          <ListToolbar
            search={
              <SearchInput label={t('sendersPage.search')} placeholder={t('sendersPage.searchPlaceholder')} value={search} onChange={setSearch} />
            }
            active={f.active + (search ? 1 : 0)}
            onReset={() => {
              setSearch('')
              f.reset()
            }}
            sort={{ options: sortOptions.map((o) => ({ ...o, label: t(o.label) })), value: sorting, onChange: setSorting }}
            segments={
              <Segmented<SenderSegment>
                label={t('sendersPage.show')}
                value={segment}
                onChange={setSegment}
                options={(
                  [
                    ['all', msg('alertsPage.all')],
                    ['review', msg('sendersPage.needsReview')],
                    ['passing', msg('senders.state.passing')],
                    ['approved', msg('senders.approved')],
                  ] as const
                ).map(([value, label]) => ({
                  value,
                  label: (
                    <>
                      {t(label)} <span className="num ml-1 text-ink-3">{counts[value]}</span>
                    </>
                  ),
                }))}
              />
            }
          >
            <Filters />
          </ListToolbar>
          <Card>
            {rows.length > 0 && <CardHeader title={t('sendersPage.listTitle', { count: rows.length })} description={t('sendersPage.listHelp')} />}
            {list.length === 0 ? (
              <EmptyState icon={<Send />} title={t('sendersPage.empty')}>
                {t('sendersPage.emptyHelp')}
              </EmptyState>
            ) : rows.length === 0 ? (
              <EmptyState icon={<Send />} title={t('sendersPage.noMatch')} />
            ) : (
              <DataTable
                label={t('nav.senders')}
                columns={columns}
                data={rows}
                rowKey={(s) => s.key}
                sorting={sorting}
                onSortingChange={setSorting}
                onRowClick={(s) => drawer.open(s.key)}
                rowClassName={(s) => (senderSegment(s) === 'review' ? 'failing' : undefined)}
              />
            )}
          </Card>
        </div>
      )}
      <SenderDrawer
        senderKey={drawer.value}
        listed={list.find((s) => s.key === drawer.value)}
        query={q}
        onClose={drawer.close}
        onApprove={setApproving}
      />
      <ApproveModal sender={approving} onClose={() => setApproving(null)} />
      {canAdmin && (
        <ApprovalsModal open={managing} onClose={() => setManaging(false)} providerNames={providerNames} />
      )}
    </>
  )
}

/** SenderName links to the sender's drawer, keeping the filters. */
function SenderName({ s }: { s: Sender }) {
  const { t } = useTranslation()
  const { search } = useLocation()
  const p = new URLSearchParams(search)
  p.set('sender', s.key)
  return (
    <Link to={`?${p}`} className="flex max-w-full items-center gap-2.5 text-left">
      <SenderAvatar s={s} />
      <span className="min-w-0">
        <span className="block max-w-64 truncate font-medium" title={s.name}>
          {s.name}
        </span>
        <span className="block text-xs text-ink-3">
          {senderKindLabel(s.kind)}
          {s.kind !== 'ip' && ` · ${t('topSenders.ipCount', { count: s.ip_count })}`}
          {s.forwards && ` · ${t('sendersPage.forwards')}`}
        </span>
      </span>
    </Link>
  )
}

/**
 * RowApprove offers approval in the list for senders worth approving. On passing senders it appears
 * on hover; spoofing senders are approved only from the drawer, after reading why they fail.
 */
function RowApprove({ s, onApprove }: { s: Sender; onApprove: (s: Sender) => void }) {
  const { t } = useTranslation()
  const state = senderState(s)
  if (s.is_approved || state === 'spoofing' || approveTargets(s).length === 0) return null
  const passing = state === 'passing' && !s.provider
  return (
    <div className={clsx('flex justify-end', passing && 'row-hover-action')}>
      <Button size="sm" onClick={() => onApprove(s)}>
        <ShieldCheck /> {t('sendersPage.approve')}
      </Button>
    </div>
  )
}

/** CaseNote explains a sender that passes or is forwarded; failing senders get their explanations instead. */
function CaseNote({ s }: { s: Sender }) {
  const { t } = useTranslation()
  const state = senderState(s)
  let text: string | null = null
  if (state === 'forwarding') text = s.forwards ? t('sendersPage.forwardedBy', { name: s.name }) : t('sendersPage.forwarded')
  else if (state === 'passing' && s.spf_aligned < s.compliant) text = t('sendersPage.dkimOnly')
  if (!text) return null
  return (
    <div className="flex gap-2.5 rounded-md bg-surface-2 px-3.5 py-3 text-[13px] text-ink-2">
      <Info className="mt-0.5 size-4 shrink-0" aria-hidden />
      <span>{text}</span>
    </div>
  )
}

/** Explanations tell what fails for a sender, why, and what to do, with the records to publish. */
function Explanations({ s }: { s: Sender }) {
  const { t } = useTranslation()
  if (s.explanations.length === 0) return null
  return (
    <section className="space-y-2" aria-label={t('sendersPage.whyFailsLabel', { name: s.name })}>
      <SectionTitle>{t('sendersPage.whyFails')}</SectionTitle>
      <ul className="space-y-2">
        {[...s.explanations].sort((a, b) => s.failures[b.class] - s.failures[a.class]).map((e) => (
          <li key={e.code + (e.params.domain ?? '')} className="space-y-2 rounded-md border border-line p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={failureClassTone[e.class]}>{failureClassLabel(e.class)}</Badge>
              <span className="num text-xs text-ink-3">{t('sendersPage.failingMessages', { count: s.failures[e.class] })}</span>
            </div>
            <p className="text-sm font-medium">{explanationText(e, 'title')}</p>
            <p className="text-sm text-ink-2">{explanationText(e, 'text')}</p>
            {e.link && (
              <a
                href={e.link}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 text-xs font-medium text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
              >
                {t('sendersPage.setupGuide')} <ExternalLink className="size-3.5" aria-hidden />
              </a>
            )}
            {e.record && <SuggestedRecord type={e.record.type} name={e.record.name} value={e.record.value} />}
          </li>
        ))}
      </ul>
    </section>
  )
}

function SectionTitle({ children }: { children: ReactNode }) {
  return <h3 className="text-xs font-medium tracking-wide text-ink-3 uppercase">{children}</h3>
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md bg-surface-2 px-3.5 py-2.5">
      <div className="text-xs text-ink-3">{label}</div>
      <div className="num mt-0.5 text-lg font-medium">{value}</div>
    </div>
  )
}

/** authTone grades a reported result: aligned passes are good, unaligned passes only half. */
function authTone(r: AuthResult): [Tone, string] {
  if (r.result !== 'pass') return ['critical', r.result || 'none'] // i18n-ignore
  return r.aligned ? ['good', 'pass'] : ['warning', i18n.t('sendersPage.passNotAligned')]
}

function AuthList({ label, results, empty }: { label: string; results: AuthResult[]; empty: string }) {
  const { t } = useTranslation()
  return (
    <div>
      <div className="mb-1.5 text-xs text-ink-3">{label}</div>
      {results.length === 0 ? (
        <Badge tone="critical">{empty}</Badge>
      ) : (
        <ul className="space-y-1.5">
          {results.map((r) => {
            const [tone, text] = authTone(r)
            return (
              <li key={`${r.domain}/${r.selector ?? ''}/${r.result}`} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                <span className="min-w-0 break-all">{r.domain || t('sendersPage.noDomain')}</span>
                {r.selector && <span className="rounded bg-surface-2 px-1.5 font-mono text-xs text-ink-2">{r.selector}</span>}
                <Badge tone={tone}>{text}</Badge>
                <span className="num ml-auto text-xs text-ink-3">{fmtNumber(r.messages)}</span>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

const drawerIPs = 10

function SenderDrawer({
  senderKey,
  listed,
  query,
  onClose,
  onApprove,
}: {
  senderKey: string | null
  listed?: Sender
  query: string
  onClose: () => void
  onApprove: (s: Sender) => void
}) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const details = useQuery({
    queryKey: ['sender', orgId, senderKey, query],
    queryFn: () => api.get<SenderDetails>(`${base}/senders/${encodeURIComponent(senderKey!)}${query}`),
    enabled: senderKey !== null,
  })
  const s: Sender | undefined = details.data ?? listed
  const approvals = useQuery({
    queryKey: ['approved-senders', orgId],
    queryFn: () => api.get<ApprovedSender[]>(`${base}/approved-senders`),
    enabled: canAdmin && !!s && s.approved > 0,
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/approved-senders/${id}`),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['senders', orgId] })
      void qc.invalidateQueries({ queryKey: ['sender', orgId] })
      void qc.invalidateQueries({ queryKey: ['approved-senders', orgId] })
    },
  })
  const covering = s && approvals.data ? approvalsFor(s, approvals.data, details.data?.ips) : []
  const domains = useDomains()
  const domainName = (id: string | null) =>
    id ? (domains.data?.find((d) => d.id === id)?.name ?? t('sendersPage.removedDomainInline')) : t('sendersPage.allDomainsInline')
  const state = s && senderState(s)

  return (
    <Sheet open={senderKey !== null} onOpenChange={(o) => !o && onClose()}>
      <SheetContent aria-describedby={undefined}>
        <SheetHeader
          title={s?.name ?? senderKey ?? ''}
          description={
            s &&
            [
              senderKindLabel(s.kind),
              s.kind !== 'ip' && t('topSenders.ipCount', { count: s.ip_count }),
              t('sendersPage.seen', { from: fmtDate(s.first_seen), to: fmtDate(s.last_seen) }),
            ]
              .filter(Boolean)
              .join(' · ')
          }
          icon={s && <SenderAvatar s={s} size="lg" color />}
        />
        <SheetBody className="space-y-5">
          {details.error && !s && <ErrorBox error={details.error} />}
          {!s ? (
            details.isPending && <Spinner />
          ) : (
            <>
              <div className="flex flex-wrap gap-1.5">
                <SenderStatus s={s} />
                {s.approved > 0 ? <ApprovedChip partly={!s.is_approved} /> : <Badge tone="neutral">{t('sendersPage.notApproved')}</Badge>}
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Stat label={t('reports.messages')} value={fmtNumber(s.messages)} />
                <Stat label={t('reports.dmarcPass')} value={fmtPercent(s.compliant, s.messages)} />
                <Stat label={t('dashboard.dkimAligned')} value={fmtPercent(s.dkim_aligned, s.messages, 0)} />
                <Stat label={t('dashboard.spfAligned')} value={fmtPercent(s.spf_aligned, s.messages, 0)} />
              </div>
              <CaseNote s={s} />
              <Explanations s={s} />
              <section className="space-y-2">
                <SectionTitle>
                  {t('sendersPage.ips')}
                  {s.ip_count > Math.min(drawerIPs, s.ips.length) && (
                    <span className="font-normal tracking-normal normal-case">
                      {' '}
                      · {t('sendersPage.topOf', { top: Math.min(drawerIPs, s.ips.length), count: s.ip_count })}
                    </span>
                  )}
                </SectionTitle>
                <ul className="divide-y divide-line">
                  {s.ips.slice(0, drawerIPs).map((ip) => (
                    <li key={ip.ip} className="flex items-start justify-between gap-3 py-2">
                      <div className="min-w-0">
                        <div className="font-mono text-xs break-all">{ip.ip}</div>
                        <div className="truncate text-xs text-ink-3" title={ip.ptr}>
                          {ip.ptr || t('report.noPtr')}
                        </div>
                        {(ip.asn || ip.country) && (
                          <div className="text-xs text-ink-3">
                            {[ip.country, ip.asn && `AS${ip.asn}${ip.as_org ? ` ${ip.as_org}` : ''}`].filter(Boolean).join(' · ')}
                          </div>
                        )}
                      </div>
                      <span className="num shrink-0 text-sm">{fmtNumber(ip.messages)}</span>
                    </li>
                  ))}
                </ul>
              </section>
              <section className="space-y-3">
                <SectionTitle>{t('sendersPage.authentication')}</SectionTitle>
                {details.data ? (
                  <>
                    <AuthList label={t('sendersPage.dkimDomains')} results={details.data.dkim} empty={t('sendersPage.notSigned')} />
                    <AuthList label={t('sendersPage.spfDomains')} results={details.data.spf} empty={t('sendersPage.noSpf')} />
                  </>
                ) : details.error ? (
                  <ErrorBox error={details.error} />
                ) : (
                  <Spinner />
                )}
              </section>
              {details.data && details.data.domains.length > 0 && (
                <section className="space-y-2">
                  <SectionTitle>{t('alertsPage.ev.domains')}</SectionTitle>
                  <ul className="divide-y divide-line">
                    {details.data.domains.map((d) => (
                      <li key={d.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 py-2 sm:grid-cols-[minmax(0,1fr)_8rem_auto]">
                        <span className="truncate text-sm">{d.name}</span>
                        <span className="hidden sm:block">
                          <RateBar value={ratio(d.compliant, d.messages)} label={fmtPercent(d.compliant, d.messages, 0)} />
                        </span>
                        <span className="num text-right text-xs text-ink-3">
                          {t('dashboard.messages', { count: d.messages })}
                        </span>
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              {covering.length > 0 && (
                <section className="space-y-2">
                  <SectionTitle>{t('sendersPage.approvedBy')}</SectionTitle>
                  <ul className="divide-y divide-line">
                    {covering.map((a) => (
                      <li key={a.id} className="flex items-start justify-between gap-3 py-2">
                        <div className="min-w-0 text-sm">
                          <div className="break-all">
                            {a.provider
                              ? t('senders.approve.provider', { name: s.name })
                              : a.ptr_domain
                                ? t('senders.approve.domain', { domain: a.ptr_domain })
                                : a.ip_range}
                          </div>
                          <div className="text-xs text-ink-3">
                            {t('sendersPage.approvalFor', { domain: domainName(a.domain_id), date: fmtDate(a.created_at) })}
                            {a.note && ` · ${a.note}`}
                          </div>
                        </div>
                        <Button size="sm" loading={revoke.isPending && revoke.variables === a.id} onClick={() => revoke.mutate(a.id)}>
                          {t('sendersPage.revoke')}
                        </Button>
                      </li>
                    ))}
                  </ul>
                  {revoke.error && <ErrorBox error={revoke.error} />}
                </section>
              )}
            </>
          )}
        </SheetBody>
        {canAdmin && s && !s.is_approved && approveTargets(s).length > 0 && (
          <SheetFooter>
            {state === 'spoofing' ? (
              <Button onClick={() => onApprove(s)}>
                <ShieldAlert /> {t('sendersPage.approveAnyway')}
              </Button>
            ) : (
              <Button variant="primary" onClick={() => onApprove(s)}>
                <ShieldCheck /> {t('sendersPage.approveSender')}
              </Button>
            )}
          </SheetFooter>
        )}
      </SheetContent>
    </Sheet>
  )
}

/** DomainScope picks whether an approval covers all domains or one. */
function DomainScope({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation()
  const domains = useDomains()
  return (
    <Field label={t('alertsPage.ev.domains')}>
      <Select value={value} onChange={(e) => onChange(e.target.value)} className="w-full">
        <option value="">{t('sendersPage.allDomains')}</option>
        {domains.data?.map((d) => (
          <option key={d.id} value={d.id}>
            {t('sendersPage.domainOnly', { domain: d.name })}
          </option>
        ))}
      </Select>
    </Field>
  )
}

function useApprove(onDone: () => void) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: ApprovedSenderInput) => api.post<ApprovedSender>(`${base}/approved-senders`, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['senders', orgId] })
      void qc.invalidateQueries({ queryKey: ['sender', orgId] })
      void qc.invalidateQueries({ queryKey: ['approved-senders', orgId] })
      onDone()
    },
  })
}

const targetInput = (t: ApproveTarget) =>
  t.kind === 'provider' ? { provider: t.provider } : t.kind === 'ptr_domain' ? { ptr_domain: t.ptr_domain } : { ip_range: t.ip_range }

/** ApproveModal approves a sender: what is approved, for which domains, what changes, and a note. */
function ApproveModal({ sender, onClose }: { sender: Sender | null; onClose: () => void }) {
  const { t } = useTranslation()
  const f = useFilters()
  const targets = sender ? approveTargets(sender) : []
  const group = targets.find((t) => t.kind !== 'ip_range')
  const ips = targets.filter((t) => t.kind === 'ip_range')
  const [whole, setWhole] = useState(true)
  const [ip, setIP] = useState('')
  const [domain, setDomain] = useState(f.domainId)
  const [note, setNote] = useState('')
  const approve = useApprove(onClose)
  const [shown, setShown] = useState(sender)
  // Reset the form whenever another sender is picked.
  if (sender !== shown) {
    setShown(sender)
    setWhole(true)
    setIP(ips[0]?.ip_range ?? '')
    setDomain(f.domainId)
    setNote('')
    approve.reset()
  }
  const target = group && whole ? group : ips.find((t) => t.ip_range === ip)
  const spoofing = sender && senderState(sender) === 'spoofing'

  return (
    <Modal
      open={!!sender}
      onClose={onClose}
      title={sender ? t('sendersPage.approveName', { name: sender.name }) : t('sendersPage.approve')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            variant="primary"
            loading={approve.isPending}
            disabled={!target}
            onClick={() => target && approve.mutate({ ...targetInput(target), domain_id: domain || null, note })}
          >
            {t('sendersPage.approve')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {spoofing && (
          <div className="flex gap-2.5 rounded-md bg-critical-soft px-3.5 py-3 text-[13px] text-critical-ink">
            <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>{t('sendersPage.spoofingWarning')}</span>
          </div>
        )}
        <fieldset className="space-y-2">
          <legend className="mb-1 text-xs font-medium text-ink-2">{t('sendersPage.whatToApprove')}</legend>
          {group && (
            <label className="flex items-start gap-2.5 text-sm">
              <input type="radio" name="approve-target" checked={whole} onChange={() => setWhole(true)} className="mt-1 accent-accent" />
              <span>
                {group.label}
                <span className="block text-xs text-ink-3">
                  {group.kind === 'provider' ? t('sendersPage.providerHelp') : t('sendersPage.domainHelp')}
                </span>
              </span>
            </label>
          )}
          {ips.length > 0 && (
            <label className="flex items-start gap-2.5 text-sm">
              {group && (
                <input type="radio" name="approve-target" checked={!whole} onChange={() => setWhole(false)} className="mt-1 accent-accent" />
              )}
              <span className="min-w-0 flex-1">
                {ips.length === 1 ? t('sendersPage.onlyIp', { ip: ips[0].ip_range }) : t('sendersPage.oneIp')}
                {ips.length > 1 && (
                  <Select
                    aria-label={t('alertsPage.ev.ip')}
                    value={ip}
                    onFocus={() => setWhole(false)}
                    onChange={(e) => {
                      setIP(e.target.value)
                      setWhole(false)
                    }}
                    className="mt-1.5 w-full font-mono"
                  >
                    {ips.map((t) => (
                      <option key={t.ip_range} value={t.ip_range}>
                        {t.ip_range}
                      </option>
                    ))}
                  </Select>
                )}
              </span>
            </label>
          )}
        </fieldset>
        <DomainScope value={domain} onChange={setDomain} />
        <div className="rounded-md bg-surface-2 px-3.5 py-3 text-[13px] text-ink-2">
          <p className="font-medium text-ink">{t('sendersPage.onceApproved')}</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-4">
            <li>{t('sendersPage.onceApproved1')}</li>
            <li>{t('sendersPage.onceApproved2')}</li>
            <li>{t('sendersPage.onceApproved3')}</li>
          </ul>
        </div>
        <Field label={t('sendersPage.note')} hint={t('sendersPage.noteHint')}>
          <Input value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} />
        </Field>
        {approve.error && <ErrorBox error={approve.error} />}
      </div>
    </Modal>
  )
}

function ApprovalsModal({
  open,
  onClose,
  providerNames,
}: {
  open: boolean
  onClose: () => void
  providerNames: Map<string, string>
}) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const domains = useDomains()
  const approvals = useQuery({
    queryKey: ['approved-senders', orgId],
    queryFn: () => api.get<ApprovedSender[]>(`${base}/approved-senders`),
    enabled: open,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/approved-senders/${id}`),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['senders', orgId] })
      void qc.invalidateQueries({ queryKey: ['sender', orgId] })
      void qc.invalidateQueries({ queryKey: ['approved-senders', orgId] })
    },
  })
  const [range, setRange] = useState('')
  const [domain, setDomain] = useState('')
  const add = useApprove(() => setRange(''))
  const domainName = (id: string | null) =>
    id ? (domains.data?.find((d) => d.id === id)?.name ?? t('sendersPage.removedDomain')) : t('sendersPage.allDomains')

  return (
    <Modal open={open} onClose={onClose} title={t('sendersPage.approvedSenders')}>
      <div className="space-y-5">
        {approvals.error && <ErrorBox error={approvals.error} />}
        {approvals.isPending ? (
          <Spinner />
        ) : approvals.data?.length === 0 ? (
          <p className="text-sm text-ink-3">{t('sendersPage.noApprovals')}</p>
        ) : (
          <ul className="divide-y divide-line rounded-md border border-line">
            {approvals.data?.map((a) => (
              <li key={a.id} className="flex items-start justify-between gap-3 px-3 py-2">
                <div className="min-w-0 text-sm">
                  <div className={clsx('font-medium break-all', a.ip_range && 'font-mono text-xs')}>
                    {a.provider
                      ? (providerNames.get(a.provider) ?? a.provider)
                      : a.ptr_domain
                        ? t('sendersPage.serversIn', { domain: a.ptr_domain })
                        : a.ip_range}
                  </div>
                  <div className="text-xs text-ink-3">
                    {t('sendersPage.approvalAdded', { domain: domainName(a.domain_id), date: fmtDate(a.created_at) })}
                    {a.note && ` · ${a.note}`}
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t('sendersPage.removeApproval')}
                  loading={remove.isPending && remove.variables === a.id}
                  onClick={() => remove.mutate(a.id)}
                >
                  <Trash2 className="size-4" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        {remove.error && <ErrorBox error={remove.error} />}
        <form
          className="space-y-3 border-t border-line pt-4"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate({ ip_range: range.trim(), domain_id: domain || null })
          }}
        >
          <h3 className="text-sm font-semibold">{t('sendersPage.approveRangeTitle')}</h3>
          <Field label={t('sendersPage.range')} hint={t('sendersPage.rangeHint')}>
            <Input value={range} onChange={(e) => setRange(e.target.value)} className="font-mono" required />
          </Field>
          <DomainScope value={domain} onChange={setDomain} />
          {add.error && <ErrorBox error={add.error} />}
          <div className="flex justify-end">
            <Button type="submit" variant="primary" loading={add.isPending}>
              {t('sendersPage.approveRange')}
            </Button>
          </div>
        </form>
      </div>
    </Modal>
  )
}
