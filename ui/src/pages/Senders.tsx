import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, ExternalLink, Send, ShieldCheck, Trash2 } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'

import { SuggestedRecord } from '../components/CopyButton'
import { DataTable, ListToolbar, SearchInput } from '../components/DataTable'
import { Filters } from '../components/Filters'
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  ErrorBox,
  Field,
  Input,
  Modal,
  PageHeader,
  RateBar,
  Select,
  Spinner,
  Table,
  Td,
  Th,
} from '../components/ui'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { failingTotal, failureClassLabel, failureClassTone, topFailureClass } from '../lib/failures'
import { fmtDate, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import { senderConcerning, senderKindLabel } from '../lib/senders'
import { columnHelper } from '../lib/table'
import type { ApprovedSender, ApprovedSenderInput, Sender, SenderIP } from '../lib/types'

/** What an admin is about to approve: a provider, or an IP address or range. */
type ApproveTarget =
  | { provider: string; label: string }
  | { ip_range: string; label: string }
  | { ptr_domain: string; label: string }

const col = columnHelper<Sender>()
const sortOptions = [
  { label: 'Messages', sorting: [{ id: 'messages', desc: true }] },
  { label: 'DMARC pass', sorting: [{ id: 'pass', desc: false }] },
  { label: 'Name', sorting: [{ id: 'name', desc: false }] },
]

export default function SendersPage() {
  const { orgId, base, canAdmin } = useOrg()
  const f = useFilters()
  const q = qs(f.query)
  const senders = useQuery({
    queryKey: ['senders', orgId, q],
    queryFn: () => api.get<Sender[]>(`${base}/senders${q}`),
  })
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [approving, setApproving] = useState<ApproveTarget | null>(null)
  const [managing, setManaging] = useState(false)
  const [search, setSearch] = useState(() => new URLSearchParams(location.search).get('q') ?? '')
  const [sorting, setSorting] = useState(sortOptions[0].sorting)
  const exportCSV = useExportCSV(`${base}/senders`, q, 'senders')

  const toggle = useCallback((key: string) => {
    setOpen((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })
  }, [])
  const list = useMemo(() => senders.data ?? [], [senders.data])
  const rows = useMemo(() => {
    const term = search.trim().toLowerCase()
    return term ? list.filter((s) => s.name.toLowerCase().includes(term) || s.key.toLowerCase().includes(term)) : list
  }, [list, search])
  const failing = list.filter((s) => !s.is_approved && senderConcerning(s) > 0).length
  const providerNames = new Map(list.filter((s) => s.provider).map((s) => [s.provider!, s.name]))

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: 'Sender',
          meta: { primary: true },
          cell: ({ row: { original: s } }) => <SenderName s={s} open={open.has(s.key)} onToggle={() => toggle(s.key)} />,
        }),
        col.display({ id: 'status', header: 'Status', cell: ({ row: { original: s } }) => <SenderStatusCell s={s} /> }),
        col.accessor('messages', { header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.accessor((s) => ratio(s.compliant, s.messages), {
          id: 'pass',
          header: 'DMARC pass',
          cell: ({ row: { original: s } }) => (
            <RateBar value={ratio(s.compliant, s.messages)} label={fmtPercent(s.compliant, s.messages)} />
          ),
        }),
        col.display({
          id: 'aligned',
          header: 'Aligned',
          meta: { secondary: true },
          cell: ({ row: { original: s } }) => (
            <span className="num text-xs whitespace-nowrap text-ink-2">
              DKIM {fmtPercent(s.dkim_aligned, s.messages, 0)} · SPF {fmtPercent(s.spf_aligned, s.messages, 0)}
            </span>
          ),
        }),
        ...(canAdmin
          ? [
              col.display({
                id: 'approve',
                cell: ({ row: { original: s } }) => <ApproveButton s={s} onApprove={setApproving} />,
              }),
            ]
          : []),
      ]),
    [open, canAdmin, toggle],
  )

  return (
    <>
      <PageHeader
        title="Senders"
        description="Services and servers sending mail as your domains, grouped by provider or network."
        secondary={[exportCSV]}
        actions={
          canAdmin && (
            <Button onClick={() => setManaging(true)}>
              <ShieldCheck /> Approved senders
            </Button>
          )
        }
      />
      <ListToolbar
        search={<SearchInput label="Search senders" placeholder="Search senders or IPs…" value={search} onChange={setSearch} />}
        active={f.active + (search ? 1 : 0)}
        onReset={() => {
          setSearch('')
          f.reset()
        }}
        sort={{ options: sortOptions, value: sorting, onChange: setSorting }}
      >
        <Filters />
      </ListToolbar>
      {senders.error && <ErrorBox error={senders.error} />}
      {senders.isPending ? (
        <Card>
          <Spinner />
        </Card>
      ) : list.length === 0 ? (
        <Card>
          <EmptyState icon={<Send />} title="No senders in this period">
            Senders appear once aggregate reports for your domains are imported.
          </EmptyState>
        </Card>
      ) : (
        <Card>
          <CardHeader
            title={`${fmtNumber(list.length)} ${list.length === 1 ? 'sender' : 'senders'}`}
            description={
              failing > 0
                ? `${fmtNumber(failing)} unapproved ${failing === 1 ? 'sender fails' : 'senders fail'} DMARC: approve the ones you use and fix their setup, or treat the rest as spoofing.`
                : 'Approve the services you use, so unknown senders stand out.'
            }
          />
          {rows.length === 0 ? (
            <EmptyState icon={<Send />} title="No matching senders" />
          ) : (
            <DataTable
              label="Senders"
              columns={columns}
              data={rows}
              rowKey={(s) => s.key}
              sorting={sorting}
              onSortingChange={setSorting}
              onRowClick={(s) => toggle(s.key)}
              rowClassName={(s) => (!s.is_approved && senderConcerning(s) > 0 ? 'failing' : undefined)}
              renderDetail={(s) =>
                open.has(s.key) ? (
                  <div className="space-y-4">
                    <Explanations s={s} />
                    <IPList s={s} onApprove={canAdmin && !s.provider ? setApproving : undefined} />
                  </div>
                ) : null
              }
            />
          )}
        </Card>
      )}
      <ApproveModal target={approving} onClose={() => setApproving(null)} />
      {canAdmin && <ApprovalsModal open={managing} onClose={() => setManaging(false)} providerNames={providerNames} />}
    </>
  )
}

function SenderStatus({ s }: { s: Sender }) {
  if (s.is_approved) return <Badge tone="good">Approved</Badge>
  if (senderConcerning(s) > 0) return <Badge tone="critical">Unapproved, failing</Badge>
  if (s.approved > 0) return <Badge tone="info">Partly approved</Badge>
  return <Badge tone="neutral">Unapproved</Badge>
}

function SenderName({ s, open, onToggle }: { s: Sender; open: boolean; onToggle: () => void }) {
  const Toggle = open ? ChevronDown : ChevronRight
  return (
    <button
      type="button"
      className="flex max-w-full items-center gap-2.5 text-left"
      aria-expanded={open}
      aria-label={`${open ? 'Hide' : 'Show'} the details of ${s.name}`}
      onClick={onToggle}
    >
      <Toggle className="size-4 shrink-0 text-ink-3" aria-hidden />
      <span
        className="num grid size-8 shrink-0 place-items-center rounded-md border border-line bg-surface-2 text-xs text-ink-2"
        aria-hidden
      >
        {s.name.charAt(0).toUpperCase()}
      </span>
      <span className="min-w-0">
        <span className="block max-w-64 truncate font-medium" title={s.name}>
          {s.name}
        </span>
        <span className="block text-xs text-ink-3">
          {senderKindLabel[s.kind]}
          {s.kind !== 'ip' && ` · ${fmtNumber(s.ip_count)} ${s.ip_count === 1 ? 'IP' : 'IPs'}`}
          {s.forwards && ' · forwards mail'}
        </span>
      </span>
    </button>
  )
}

function SenderStatusCell({ s }: { s: Sender }) {
  const top = topFailureClass(s.failures)
  return (
    <div className="flex flex-col items-end gap-1 sm:items-start">
      <SenderStatus s={s} />
      {top && (
        <span className="text-xs text-ink-3">
          {failingTotal(s.failures) > s.failures[top] ? `Mostly ${failureClassLabel[top].toLowerCase()}` : failureClassLabel[top]}
        </span>
      )}
    </div>
  )
}

function ApproveButton({ s, onApprove }: { s: Sender; onApprove: (t: ApproveTarget) => void }) {
  // Providers and reverse DNS groups are approved as a whole, networks through their IPs.
  const target: ApproveTarget | null = s.provider
    ? { provider: s.provider, label: s.name }
    : s.kind === 'domain'
      ? { ptr_domain: s.key, label: s.key }
      : s.kind === 'ip'
        ? { ip_range: s.key, label: s.key }
        : null
  if (!target || s.is_approved) return null
  return (
    <div className="flex justify-end">
      <Button size="sm" onClick={() => onApprove(target)}>
        Approve
      </Button>
    </div>
  )
}

/** Explanations tell what fails for a sender, why, and what to do, with the records to publish. */
function Explanations({ s }: { s: Sender }) {
  if (s.explanations.length === 0) return null
  return (
    <section className="space-y-2" aria-label={`Why mail from ${s.name} fails`}>
      <h3 className="text-sm font-semibold">Why it fails</h3>
      <ul className="space-y-2">
        {s.explanations.map((e) => (
          <li key={e.code + (e.params.domain ?? '')} className="space-y-2 rounded-md border border-line bg-surface p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={failureClassTone[e.class]}>{failureClassLabel[e.class]}</Badge>
              <span className="tabular text-xs text-ink-3">{fmtNumber(s.failures[e.class])} failing messages</span>
            </div>
            <p className="text-sm font-medium">{e.title}</p>
            <p className="max-w-3xl text-sm text-ink-2">{e.text}</p>
            {e.link && (
              <a
                href={e.link}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 text-xs font-medium text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
              >
                Setup guide <ExternalLink className="size-3.5" aria-hidden />
              </a>
            )}
            {e.record && <SuggestedRecord type={e.record.type} name={e.record.name} value={e.record.value} />}
          </li>
        ))}
      </ul>
    </section>
  )
}

function IPList({ s, onApprove }: { s: Sender; onApprove?: (t: ApproveTarget) => void }) {
  return (
    <div className="space-y-2">
      <div className="overflow-hidden rounded-md bg-surface">
        <Table>
          <thead>
            <tr>
              <Th>IP address</Th>
              <Th>Network</Th>
              <Th className="text-right">Messages</Th>
              <Th>DMARC pass</Th>
              <Th>Status</Th>
              {onApprove && <Th />}
            </tr>
          </thead>
          <tbody>
            {s.ips.map((ip) => (
              <IPRow key={ip.ip} ip={ip} onApprove={onApprove} />
            ))}
          </tbody>
        </Table>
      </div>
      <p className="text-xs text-ink-3">
        Seen from {fmtDate(s.first_seen)} to {fmtDate(s.last_seen)}
        {s.ip_count > s.ips.length && ` · the ${s.ips.length} busiest of ${fmtNumber(s.ip_count)} IP addresses`}.
      </p>
    </div>
  )
}

function IPRow({ ip, onApprove }: { ip: SenderIP; onApprove?: (t: ApproveTarget) => void }) {
  const approved = ip.messages > 0 && ip.approved === ip.messages
  return (
    <tr>
      <Td>
        <div className="font-mono text-xs">{ip.ip}</div>
        <div className="max-w-64 truncate text-xs text-ink-3" title={ip.ptr}>
          {ip.ptr || 'no reverse DNS'}
        </div>
      </Td>
      <Td className="text-xs text-ink-2">
        {ip.as_org ? `${ip.as_org} (AS${ip.asn})` : ip.asn ? `AS${ip.asn}` : '–'}
        {ip.country && <span className="ml-1 text-ink-3">· {ip.country}</span>}
      </Td>
      <Td className="tabular text-right">{fmtNumber(ip.messages)}</Td>
      <Td>
        <RateBar value={ratio(ip.compliant, ip.messages)} label={fmtPercent(ip.compliant, ip.messages)} />
      </Td>
      <Td>{approved ? <Badge tone="good">Approved</Badge> : <Badge tone="neutral">Unapproved</Badge>}</Td>
      {onApprove && (
        <Td className="text-right">
          {!approved && (
            <Button size="sm" variant="ghost" onClick={() => onApprove({ ip_range: ip.ip, label: ip.ip })}>
              Approve IP
            </Button>
          )}
        </Td>
      )}
    </tr>
  )
}

/** DomainScope picks whether an approval covers all domains or one. */
function DomainScope({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const domains = useDomains()
  return (
    <Field label="Domains">
      <Select value={value} onChange={(e) => onChange(e.target.value)} className="w-full">
        <option value="">All domains</option>
        {domains.data?.map((d) => (
          <option key={d.id} value={d.id}>
            {d.name} only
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
    mutationFn: (in_: ApprovedSenderInput) => api.post<ApprovedSender>(`${base}/approved-senders`, in_),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['senders', orgId] })
      void qc.invalidateQueries({ queryKey: ['approved-senders', orgId] })
      onDone()
    },
  })
}

function ApproveModal({ target, onClose }: { target: ApproveTarget | null; onClose: () => void }) {
  const f = useFilters()
  const [domain, setDomain] = useState(f.domainId)
  const [note, setNote] = useState('')
  const approve = useApprove(onClose)
  const [shown, setShown] = useState(target)
  // Reset the form whenever another sender is picked.
  if (target !== shown) {
    setShown(target)
    setDomain(f.domainId)
    setNote('')
    approve.reset()
  }
  return (
    <Modal
      open={!!target}
      onClose={onClose}
      title={target ? `Approve ${target.label}` : 'Approve'}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="primary"
            loading={approve.isPending}
            onClick={() =>
              target &&
              approve.mutate({
                ...('provider' in target
                  ? { provider: target.provider }
                  : 'ptr_domain' in target
                    ? { ptr_domain: target.ptr_domain }
                    : { ip_range: target.ip_range }),
                domain_id: domain || null,
                note,
              })
            }
          >
            Approve
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-ink-2">
          {target && 'provider' in target
            ? `Mail from any ${target.label} server counts as yours. Failures then point to a setup problem rather than spoofing.`
            : target && 'ptr_domain' in target
              ? `Mail from every server whose reverse DNS ends in ${target.label} counts as yours, including servers seen later. Failures then point to a setup problem rather than spoofing.`
              : 'Mail from this address counts as yours. Failures then point to a setup problem rather than spoofing.'}
        </p>
        <DomainScope value={domain} onChange={setDomain} />
        <Field label="Note" hint="Optional, e.g. what the service is used for.">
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
      void qc.invalidateQueries({ queryKey: ['approved-senders', orgId] })
    },
  })
  const [range, setRange] = useState('')
  const [domain, setDomain] = useState('')
  const add = useApprove(() => setRange(''))
  const domainName = (id: string | null) => (id ? (domains.data?.find((d) => d.id === id)?.name ?? 'Removed domain') : 'All domains')

  return (
    <Modal open={open} onClose={onClose} title="Approved senders">
      <div className="space-y-5">
        {approvals.error && <ErrorBox error={approvals.error} />}
        {approvals.isPending ? (
          <Spinner />
        ) : approvals.data?.length === 0 ? (
          <p className="text-sm text-ink-3">No approved senders yet. Approve providers and servers from the list.</p>
        ) : (
          <ul className="divide-y divide-line rounded-md border border-line">
            {approvals.data?.map((a) => (
              <li key={a.id} className="flex items-start justify-between gap-3 px-3 py-2">
                <div className="min-w-0 text-sm">
                  <div className={clsx('font-medium break-all', a.ip_range && 'font-mono text-xs')}>
                    {a.provider
                      ? (providerNames.get(a.provider) ?? a.provider)
                      : a.ptr_domain
                        ? `Servers in ${a.ptr_domain}`
                        : a.ip_range}
                  </div>
                  <div className="text-xs text-ink-3">
                    {domainName(a.domain_id)} · added {fmtDate(a.created_at)}
                    {a.note && ` · ${a.note}`}
                  </div>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label="Remove approval"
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
          <h3 className="text-sm font-semibold">Approve an IP range</h3>
          <Field label="IP address or CIDR range" hint="For example 192.0.2.0/24 or 2001:db8::/48.">
            <Input value={range} onChange={(e) => setRange(e.target.value)} className="font-mono" required />
          </Field>
          <DomainScope value={domain} onChange={setDomain} />
          {add.error && <ErrorBox error={add.error} />}
          <div className="flex justify-end">
            <Button type="submit" variant="primary" loading={add.isPending}>
              Approve range
            </Button>
          </div>
        </form>
      </div>
    </Modal>
  )
}
