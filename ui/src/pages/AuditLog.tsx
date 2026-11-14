import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, ChevronDown, ChevronRight, History, KeyRound, User } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { Badge, Button, Card, EmptyState, ErrorBox, Field, Input, PageHeader, Select, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { auditActionLabel, auditActionTone, auditGroups, auditTarget } from '../lib/audit'
import { fmtDateTime } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { APIToken, AuditEvent, AuditPage, Invitation, Member } from '../lib/types'

const pageSize = 50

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
  const events = log.data?.pages.flatMap((p) => p.items) ?? []
  const filtered = Object.values(filters).some(Boolean)
  const nextPageError = log.isFetchNextPageError ? log.error : null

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
          <EmptyState icon={<History className="size-8" />} title="Only admins and owners can see the audit log" />
        </Card>
      </>
    )
  }
  return (
    <>
      <PageHeader title="Audit log" description="Who changed what in this organization." actions={back} />
      <Card>
        <div className="flex flex-wrap items-end gap-3 border-b border-line px-4 py-3">
          <div className="w-full sm:w-56">
            <Field label="Actor">
              <ActorSelect value={filters.actor} onChange={(v) => setFilter('actor', v)} />
            </Field>
          </div>
          <div className="w-full sm:w-56">
            <Field label="Action">
              <Select value={filters.action} onChange={(e) => setFilter('action', e.target.value)} className="w-full">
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
            </Field>
          </div>
          <div className="w-[calc(50%-0.375rem)] sm:w-40">
            <Field label="From">
              <Input type="date" value={filters.from} max={filters.to || undefined} onChange={(e) => setFilter('from', e.target.value)} />
            </Field>
          </div>
          <div className="w-[calc(50%-0.375rem)] sm:w-40">
            <Field label="To">
              <Input type="date" value={filters.to} min={filters.from || undefined} onChange={(e) => setFilter('to', e.target.value)} />
            </Field>
          </div>
          {filtered && (
            <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
              Clear filters
            </Button>
          )}
        </div>
        {log.isPending ? (
          <Spinner />
        ) : log.error ? (
          <div className="p-4">
            <ErrorBox error={log.error} />
          </div>
        ) : events.length === 0 ? (
          <EmptyState icon={<History className="size-8" />} title={filtered ? 'No matching events' : 'No events yet'}>
            {!filtered && 'Changes to domains, sources, members and settings will show here.'}
          </EmptyState>
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th className="w-8">
                    <span className="sr-only">Details</span>
                  </Th>
                  <Th>Time</Th>
                  <Th>Actor</Th>
                  <Th>Action</Th>
                  <Th>Target</Th>
                </tr>
              </thead>
              <tbody>
                {events.map((e) => (
                  <EventRow key={e.id} event={e} />
                ))}
              </tbody>
            </Table>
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
    <Select value={value} onChange={(e) => onChange(e.target.value)} className="w-full">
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

function EventRow({ event: e }: { event: AuditEvent }) {
  const [open, setOpen] = useState(false)
  const target = auditTarget(e)
  const isToken = e.actor_token_id !== null
  const ActorIcon = isToken ? KeyRound : User
  return (
    <Fragment>
      <tr className="hover:bg-surface-2">
        <Td className="pr-0">
          <button
            type="button"
            onClick={() => setOpen(!open)}
            aria-expanded={open}
            aria-label={open ? 'Hide details' : 'Show details'}
            className="grid size-6 place-items-center rounded text-ink-3 hover:text-ink"
          >
            {open ? <ChevronDown className="size-4" aria-hidden /> : <ChevronRight className="size-4" aria-hidden />}
          </button>
        </Td>
        <Td className="whitespace-nowrap text-ink-2 tabular">{fmtDateTime(e.created_at)}</Td>
        <Td>
          <span className="flex items-center gap-1.5" title={isToken ? 'API token' : 'User'}>
            <ActorIcon className="size-3.5 shrink-0 text-ink-3" aria-label={isToken ? 'API token' : 'User'} />
            <span className="truncate">{e.actor_name || 'Unknown'}</span>
          </span>
        </Td>
        <Td>
          <Badge tone={auditActionTone(e.action)}>{auditActionLabel(e.action)}</Badge>
        </Td>
        <Td className="max-w-64 truncate" title={target !== e.target_id ? e.target_id : undefined}>
          {target === e.target_id ? <span className="font-mono text-xs">{target || '–'}</span> : target}
        </Td>
      </tr>
      {open && (
        <tr>
          <td colSpan={5} className="border-b border-line bg-surface-2 px-4 py-3">
            <dl className="mb-2 flex flex-wrap gap-x-6 gap-y-1 text-xs">
              <Detail label="Action" value={e.action} />
              <Detail label="Target" value={e.target_id ? `${e.target_type} ${e.target_id}` : e.target_type} />
              <Detail label={isToken ? 'Token ID' : 'User ID'} value={e.actor_token_id ?? e.actor_user_id ?? '–'} />
              <Detail label="IP" value={e.ip ?? '–'} />
            </dl>
            {Object.keys(e.details).length > 0 && (
              <pre className="max-h-80 overflow-auto rounded-md border border-line bg-surface p-3 font-mono text-xs whitespace-pre-wrap break-all">
                {JSON.stringify(e.details, null, 2)}
              </pre>
            )}
          </td>
        </tr>
      )}
    </Fragment>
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
