import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, ChevronDown, ChevronRight, History, KeyRound, User } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar } from '../components/DataTable'
import { Badge, Button, Card, EmptyState, ErrorBox, Input, PageHeader, Select, Spinner } from '../components/ui'
import { api, qs } from '../lib/api'
import { auditActionLabel, auditActionTone, auditGroups, auditTarget } from '../lib/audit'
import { fmtDateTime } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { columnHelper } from '../lib/table'
import type { APIToken, AuditEvent, AuditPage, Invitation, Member } from '../lib/types'

const pageSize = 50
const col = columnHelper<AuditEvent>()

export default function AuditLogPage() {
  const { orgId, base, canAdmin } = useOrg()
  const [params, setParams] = useSearchParams()
  const filters = {
    actor: params.get('actor') ?? '',
    action: params.get('action') ?? '',
    from: params.get('from') ?? '',
    to: params.get('to') ?? '',
  }
  const setFilter = (k: keyof typeof filters, v: string) =>
    setParams(
      (p) => {
        if (v) p.set(k, v)
        else p.delete(k)
        return p
      },
      { replace: true },
    )
  const log = useInfiniteQuery({
    queryKey: ['audit-log', orgId, filters],
    queryFn: ({ pageParam }) => api.get<AuditPage>(`${base}/audit-log${qs({ ...filters, cursor: pageParam, limit: pageSize })}`),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
    enabled: canAdmin,
  })
  const events = useMemo(() => log.data?.pages.flatMap((p) => p.items) ?? [], [log.data])
  const filtered = Object.values(filters).some(Boolean)
  const nextPageError = log.isFetchNextPageError ? log.error : null
  const [open, setOpen] = useState<Set<number>>(new Set())
  const toggle = useCallback((id: number) => {
    setOpen((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }, [])
  const columns = useMemo(
    () =>
      col.columns([
        col.display({
          id: 'toggle',
          meta: { hideOnPhone: true, className: 'w-8 !pr-0' },
          header: () => <span className="sr-only">Details</span>,
          cell: ({ row: { original: e } }) => (
            <button
              type="button"
              onClick={() => toggle(e.id)}
              aria-expanded={open.has(e.id)}
              aria-label={open.has(e.id) ? 'Hide details' : 'Show details'}
              className="grid size-6 place-items-center rounded text-ink-3 hover:text-ink pointer-coarse:size-11"
            >
              {open.has(e.id) ? <ChevronDown className="size-4" aria-hidden /> : <ChevronRight className="size-4" aria-hidden />}
            </button>
          ),
        }),
        col.accessor('action', {
          header: 'Action',
          meta: { primary: true },
          cell: (c) => <Badge tone={auditActionTone(c.getValue())}>{auditActionLabel(c.getValue())}</Badge>,
        }),
        col.accessor('created_at', {
          header: 'Time',
          cell: (c) => <span className="num whitespace-nowrap text-ink-2">{fmtDateTime(c.getValue())}</span>,
        }),
        col.display({ id: 'actor', header: 'Actor', cell: ({ row: { original: e } }) => <Actor e={e} /> }),
        col.display({
          id: 'target',
          header: 'Target',
          cell: ({ row: { original: e } }) => {
            const target = auditTarget(e)
            return (
              <span className="block max-w-64 truncate" title={target !== e.target_id ? e.target_id : target}>
                {target === e.target_id ? <span className="font-mono text-xs">{target || '–'}</span> : target}
              </span>
            )
          },
        }),
      ]),
    [open, toggle],
  )

  // Load the next page when the end of the list scrolls into view.
  const sentinel = useRef<HTMLDivElement>(null)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = log
  useEffect(() => {
    const el = sentinel.current
    if (!el || !hasNextPage) return
    const io = new IntersectionObserver((entries) => {
      if (entries[0].isIntersecting && !isFetchingNextPage) void fetchNextPage()
    })
    io.observe(el)
    return () => io.disconnect()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])

  const back = (
    <Link to={`/o/${orgId}/settings`}>
      <Button>
        <ArrowLeft className="size-4" aria-hidden /> Settings
      </Button>
    </Link>
  )
  if (!canAdmin) {
    return (
      <>
        <PageHeader title="Audit log" actions={back} />
        <Card>
          <EmptyState icon={<History />} title="Only admins and owners can see the audit log" />
        </Card>
      </>
    )
  }
  return (
    <>
      <PageHeader title="Audit log" description="Who changed what in this organization." actions={back} />
      <ListToolbar active={Object.values(filters).filter(Boolean).length} onReset={() => setParams({}, { replace: true })}>
        <ActorSelect value={filters.actor} onChange={(v) => setFilter('actor', v)} />
        <Select aria-label="Action" value={filters.action} onChange={(e) => setFilter('action', e.target.value)} className="max-w-56">
          <option value="">All actions</option>
          {auditGroups.map((g) => (
            <optgroup key={g.type} label={g.label}>
              <option value={`${g.type}.`}>All {g.label.toLowerCase()}</option>
              {Object.entries(g.actions).map(([a, label]) => (
                <option key={a} value={a}>
                  {label}
                </option>
              ))}
            </optgroup>
          ))}
        </Select>
        <div className="flex items-center gap-1.5">
          <Input
            type="date"
            aria-label="From"
            value={filters.from}
            max={filters.to || undefined}
            onChange={(e) => setFilter('from', e.target.value)}
            className="w-36"
          />
          <span className="text-ink-3" aria-hidden>
            –
          </span>
          <Input
            type="date"
            aria-label="To"
            value={filters.to}
            min={filters.from || undefined}
            onChange={(e) => setFilter('to', e.target.value)}
            className="w-36"
          />
        </div>
        {filtered && (
          <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
            Clear filters
          </Button>
        )}
      </ListToolbar>
      <Card>
        {log.isPending ? (
          <Spinner />
        ) : log.error ? (
          <div className="p-4">
            <ErrorBox error={log.error} />
          </div>
        ) : events.length === 0 ? (
          <EmptyState icon={<History />} title={filtered ? 'No matching events' : 'No events yet'}>
            {!filtered && 'Changes to domains, sources, members and settings will show here.'}
          </EmptyState>
        ) : (
          <>
            <DataTable
              label="Audit log"
              columns={columns}
              data={events}
              rowKey={(e) => String(e.id)}
              onRowClick={(e) => toggle(e.id)}
              sortable={false}
              renderDetail={(e) => (open.has(e.id) ? <EventDetails e={e} /> : null)}
            />
            <div ref={sentinel} className="flex justify-center px-4 py-3">
              {log.hasNextPage ? (
                <Button size="sm" loading={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
                  Load more
                </Button>
              ) : (
                <span className="text-xs text-ink-3">
                  {events.length === 1 ? '1 event' : `${events.length} events`}
                </span>
              )}
            </div>
            {nextPageError && (
              <div className="px-4 pb-4">
                <ErrorBox error={nextPageError} />
              </div>
            )}
          </>
        )}
      </Card>
    </>
  )
}

/** ActorSelect lists the members and API tokens, and keeps a selected actor that is no longer either. */
function ActorSelect({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { orgId, base } = useOrg()
  const members = useQuery({
    queryKey: ['members', orgId],
    queryFn: () => api.get<{ members: Member[]; invitations: Invitation[] }>(`${base}/members`),
  })
  const tokens = useQuery({ queryKey: ['api-tokens', orgId], queryFn: () => api.get<APIToken[]>(`${base}/api-tokens`) })
  const known = [...(members.data?.members ?? []).map((m) => m.user_id), ...(tokens.data ?? []).map((t) => t.id)]
  return (
    <Select aria-label="Actor" value={value} onChange={(e) => onChange(e.target.value)} className="max-w-56">
      <option value="">Everyone</option>
      {value && !known.includes(value) && <option value={value}>Selected actor</option>}
      {members.data && members.data.members.length > 0 && (
        <optgroup label="Members">
          {members.data.members.map((m) => (
            <option key={m.user_id} value={m.user_id}>
              {m.email || m.name}
            </option>
          ))}
        </optgroup>
      )}
      {tokens.data && tokens.data.length > 0 && (
        <optgroup label="API tokens">
          {tokens.data.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name}
            </option>
          ))}
        </optgroup>
      )}
    </Select>
  )
}

function Actor({ e }: { e: AuditEvent }) {
  const isToken = e.actor_token_id !== null
  const ActorIcon = isToken ? KeyRound : User
  return (
    <span className="flex min-w-0 items-center gap-1.5" title={isToken ? 'API token' : 'User'}>
      <ActorIcon className="size-3.5 shrink-0 text-ink-3" aria-label={isToken ? 'API token' : 'User'} />
      <span className="truncate">{e.actor_name || 'Unknown'}</span>
    </span>
  )
}

function EventDetails({ e }: { e: AuditEvent }) {
  const isToken = e.actor_token_id !== null
  return (
    <div className="text-left">
      <dl className="mb-2 flex flex-wrap gap-x-6 gap-y-1 text-xs">
        <Detail label="Action" value={e.action} />
        <Detail label="Target" value={e.target_id ? `${e.target_type} ${e.target_id}` : e.target_type} />
        <Detail label={isToken ? 'Token ID' : 'User ID'} value={e.actor_token_id ?? e.actor_user_id ?? '–'} />
        <Detail label="IP" value={e.ip ?? '–'} />
      </dl>
      {Object.keys(e.details).length > 0 && (
        <pre className="max-h-80 overflow-auto rounded-md bg-surface p-3 font-mono text-xs break-all whitespace-pre-wrap">
          {JSON.stringify(e.details, null, 2)}
        </pre>
      )}
    </div>
  )
}

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex gap-1.5">
      <dt className="text-ink-3">{label}</dt>
      <dd className="font-mono break-all">{value}</dd>
    </div>
  )
}
