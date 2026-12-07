import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ChevronDown, ChevronRight, History, KeyRound, User } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { useTranslation } from 'react-i18next'

import { DataTable, ListToolbar } from '../DataTable'
import { Badge, Button, Card, EmptyState, ErrorBox, Input, Select, Spinner } from '../ui'
import { api, qs } from '../../lib/api'
import { auditActionLabel, auditActionTone, auditGroupLabel, auditGroups, auditTarget, instanceAuditGroups } from '../../lib/audit'
import { fmtDateTime } from '../../lib/format'
import { useOrg } from '../../lib/hooks'
import { columnHelper } from '../../lib/table'
import type { APIToken, AuditEvent, AuditPage, Invitation, Member } from '../../lib/types'

const pageSize = 50
const col = columnHelper<AuditEvent>()

/**
 * AuditLog lists who changed what in the organization, for admins and owners, or in the instance,
 * for instance administrators.
 */
export function AuditLog({ scope = 'org' }: { scope?: 'org' | 'instance' }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const instance = scope === 'instance'
  // The instance page is only shown to instance administrators.
  const allowed = instance || canAdmin
  const groups = instance ? instanceAuditGroups : auditGroups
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
    queryKey: instance ? ['instance-audit-log', filters] : ['audit-log', orgId, filters],
    queryFn: ({ pageParam }) =>
      api.get<AuditPage>(`${instance ? '/instance' : base}/audit-log${qs({ ...filters, cursor: pageParam, limit: pageSize })}`),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
    enabled: allowed,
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
          header: () => <span className="sr-only">{t('alertsPage.details')}</span>,
          cell: ({ row: { original: e } }) => (
            <button
              type="button"
              onClick={() => toggle(e.id)}
              aria-expanded={open.has(e.id)}
              aria-label={open.has(e.id) ? t('audit.hideDetails') : t('audit.showDetails')}
              className="grid size-6 place-items-center rounded text-ink-3 hover:text-ink pointer-coarse:size-11"
            >
              {open.has(e.id) ? <ChevronDown className="size-4" aria-hidden /> : <ChevronRight className="size-4" aria-hidden />}
            </button>
          ),
        }),
        col.accessor('action', {
          header: t('audit.actionLabel'),
          meta: { primary: true },
          cell: (c) => <Badge tone={auditActionTone(c.getValue())}>{auditActionLabel(c.getValue())}</Badge>,
        }),
        col.accessor('created_at', {
          header: t('audit.time'),
          cell: (c) => <span className="num whitespace-nowrap text-ink-2">{fmtDateTime(c.getValue())}</span>,
        }),
        col.display({ id: 'actor', header: t('audit.actor'), cell: ({ row: { original: e } }) => <Actor e={e} /> }),
        col.display({
          id: 'target',
          header: t('audit.target'),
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
    [open, toggle, t],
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

  if (!allowed) {
    return (
      <>
        <Card>
          <EmptyState icon={<History />} title={t('audit.adminOnly')} />
        </Card>
      </>
    )
  }
  return (
    <>
      <ListToolbar active={Object.values(filters).filter(Boolean).length} onReset={() => setParams({}, { replace: true })}>
        {!instance && <ActorSelect value={filters.actor} onChange={(v) => setFilter('actor', v)} />}
        <Select aria-label={t('audit.actionLabel')} value={filters.action} onChange={(e) => setFilter('action', e.target.value)} className="max-w-56">
          <option value="">{t('audit.allActions')}</option>
          {groups.map((g) => (
            <optgroup key={g.type} label={auditGroupLabel(g.type)}>
              <option value={`${g.type}.`}>{auditGroupLabel(g.type, true)}</option>
              {g.actions.map((a) => (
                <option key={a} value={a}>
                  {auditActionLabel(a)}
                </option>
              ))}
            </optgroup>
          ))}
        </Select>
        <div className="flex items-center gap-1.5">
          <Input
            type="date"
            aria-label={t('audit.from')}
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
            aria-label={t('audit.to')}
            value={filters.to}
            min={filters.from || undefined}
            onChange={(e) => setFilter('to', e.target.value)}
            className="w-36"
          />
        </div>
        {filtered && (
          <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
            {t('audit.clearFilters')}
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
          <EmptyState icon={<History />} title={filtered ? t('audit.noMatch') : t('audit.empty')}>
            {!filtered && (instance ? t('audit.emptyHelpInstance') : t('audit.emptyHelp'))}
          </EmptyState>
        ) : (
          <>
            <DataTable
              label={t('settings.tabs.audit')}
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
                  {t('audit.loadMore')}
                </Button>
              ) : (
                <span className="text-xs text-ink-3">{t('audit.events', { count: events.length })}</span>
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
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const members = useQuery({
    queryKey: ['members', orgId],
    queryFn: () => api.get<{ members: Member[]; invitations: Invitation[] }>(`${base}/members`),
  })
  const tokens = useQuery({ queryKey: ['api-tokens', orgId], queryFn: () => api.get<APIToken[]>(`${base}/api-tokens`) })
  const known = [...(members.data?.members ?? []).map((m) => m.user_id), ...(tokens.data ?? []).map((tok) => tok.id)]
  return (
    <Select aria-label={t('audit.actor')} value={value} onChange={(e) => onChange(e.target.value)} className="max-w-56">
      <option value="">{t('audit.everyone')}</option>
      {value && !known.includes(value) && <option value={value}>{t('audit.selectedActor')}</option>}
      {members.data && members.data.members.length > 0 && (
        <optgroup label={t('settings.tabs.members')}>
          {members.data.members.map((m) => (
            <option key={m.user_id} value={m.user_id}>
              {m.email || m.name}
            </option>
          ))}
        </optgroup>
      )}
      {tokens.data && tokens.data.length > 0 && (
        <optgroup label={t('tokens.title')}>
          {tokens.data.map((tok) => (
            <option key={tok.id} value={tok.id}>
              {tok.name}
            </option>
          ))}
        </optgroup>
      )}
    </Select>
  )
}

function Actor({ e }: { e: AuditEvent }) {
  const { t } = useTranslation()
  const isToken = e.actor_token_id !== null
  const ActorIcon = isToken ? KeyRound : User
  return (
    <span className="flex min-w-0 items-center gap-1.5" title={isToken ? t('audit.apiToken') : t('audit.user')}>
      <ActorIcon className="size-3.5 shrink-0 text-ink-3" aria-label={isToken ? t('audit.apiToken') : t('audit.user')} />
      <span className="truncate">{e.actor_name || t('alertsPage.ev.unknown')}</span>
    </span>
  )
}

function EventDetails({ e }: { e: AuditEvent }) {
  const { t } = useTranslation()
  const isToken = e.actor_token_id !== null
  return (
    <div className="text-left">
      <dl className="mb-2 flex flex-wrap gap-x-6 gap-y-1 text-xs">
        <Detail label={t('audit.actionLabel')} value={e.action} />
        <Detail label={t('audit.target')} value={e.target_id ? `${e.target_type} ${e.target_id}` : e.target_type} />
        <Detail label={isToken ? t('audit.tokenId') : t('audit.userId')} value={e.actor_token_id ?? e.actor_user_id ?? '–'} />
        <Detail label={'IP'} value={e.ip ?? '–'} />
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
